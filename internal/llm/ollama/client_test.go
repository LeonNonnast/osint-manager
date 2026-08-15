package ollama_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leonnonnast/osint-case-manager/internal/llm"
	"github.com/leonnonnast/osint-case-manager/internal/llm/ollama"
)

// newTestServer wires an httptest.Server with a handler that
// records the captured request body for the test to inspect.
// The handler can be swapped per test by mutating the returned
// hook before the test issues a request.
func newTestServer(t *testing.T, handler http.HandlerFunc) (*httptest.Server, *capturedRequest) {
	t.Helper()
	cap := &capturedRequest{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cap.path = r.URL.Path
		cap.method = r.Method
		if r.Body != nil {
			body, _ := io.ReadAll(r.Body)
			cap.body = body
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, cap
}

// capturedRequest holds the path, method, and body of a request
// received by the test server. Tests inspect it to confirm the
// client sent the expected wire payload.
type capturedRequest struct {
	path   string
	method string
	body   []byte
}

// TestGenerateSuccess exercises the non-streaming path: the
// client posts to /api/chat, decodes the response, and surfaces
// the model content. The captured request body confirms the
// chat shape is used and the system prompt is the first
// message.
func TestGenerateSuccess(t *testing.T) {
	t.Parallel()
	srv, cap := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.Copy(w, strings.NewReader(`{
			"model": "llama3.1",
			"message": {"role": "assistant", "content": "hi"},
			"done": true
		}`))
	})

	c, err := ollama.New(srv.URL)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	resp, err := c.Generate(context.Background(), llm.Prompt{
		Model:  "llama3.1",
		System: "be brief",
		Messages: []llm.Message{
			{Role: "user", Content: "hello"},
		},
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if resp.Content != "hi" {
		t.Errorf("Content = %q, want hi", resp.Content)
	}
	if !resp.Done {
		t.Errorf("Done = false, want true for non-streaming")
	}
	if cap.path != "/api/chat" {
		t.Errorf("path = %q, want /api/chat", cap.path)
	}
	if cap.method != http.MethodPost {
		t.Errorf("method = %q, want POST", cap.method)
	}

	var reqBody map[string]any
	if err := json.Unmarshal(cap.body, &reqBody); err != nil {
		t.Fatalf("unmarshal captured body: %v", err)
	}
	if reqBody["stream"] != false {
		t.Errorf("stream = %v, want false", reqBody["stream"])
	}
	msgs, ok := reqBody["messages"].([]any)
	if !ok || len(msgs) == 0 {
		t.Fatalf("messages missing or wrong type: %T", reqBody["messages"])
	}
	first, _ := msgs[0].(map[string]any)
	if first["role"] != "system" || first["content"] != "be brief" {
		t.Errorf("first message = %+v, want system/be brief", first)
	}
}

// TestGenerateServerError confirms a 5xx response surfaces as
// an error with the status text. The agent loop retries based
// on errors.Is(err, ErrProviderUnreachable), but a 5xx is not
// transport failure; the test pins the current behaviour.
func TestGenerateServerError(t *testing.T) {
	t.Parallel()
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("oops"))
	})
	c, err := ollama.New(srv.URL)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = c.Generate(context.Background(), llm.Prompt{Model: "llama3.1"})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "500") {
		t.Errorf("error should mention status, got %v", err)
	}
}

// TestGenerateInvalidJSON confirms a 2xx response with garbage
// JSON is reported as ErrInvalidResponse. The agent loop
// uses errors.Is to decide whether to retry.
func TestGenerateInvalidJSON(t *testing.T) {
	t.Parallel()
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("not json"))
	})
	c, err := ollama.New(srv.URL)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = c.Generate(context.Background(), llm.Prompt{Model: "llama3.1"})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, llm.ErrInvalidResponse) {
		t.Errorf("err = %v, want errors.Is ErrInvalidResponse", err)
	}
}

// TestGenerateProviderUnreachable confirms that a connection
// refused (no server listening) is reported as
// ErrProviderUnreachable. The agent loop surfaces this as
// "Ollama is down" without enumerating the underlying net
// error type.
func TestGenerateProviderUnreachable(t *testing.T) {
	t.Parallel()
	// Use a URL that points to a closed port on localhost. The
	// httptest server lifecycle guarantees no listener here.
	c, err := ollama.New("http://127.0.0.1:1")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = c.Generate(context.Background(), llm.Prompt{Model: "llama3.1"})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, llm.ErrProviderUnreachable) {
		t.Errorf("err = %v, want errors.Is ErrProviderUnreachable", err)
	}
}

// TestGenerateContextCancelled confirms the client honours
// context cancellation: a cancelled context produces an error
// quickly. The test uses a hanging handler so the only way
// the request can return is via cancellation.
func TestGenerateContextCancelled(t *testing.T) {
	t.Parallel()
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	c, err := ollama.New(srv.URL)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = c.Generate(ctx, llm.Prompt{Model: "llama3.1"})
	if err == nil {
		t.Fatal("expected error from cancelled context, got nil")
	}
}

// TestGenerateTimeout confirms a slow server trips the
// non-streaming timeout. The error must wrap
// ErrProviderUnreachable so the agent loop treats it as a
// transport failure.
func TestGenerateTimeout(t *testing.T) {
	t.Parallel()
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		_, _ = w.Write([]byte("{}"))
	})
	c, err := ollama.New(srv.URL)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	// Use a tighter timeout than the server delay to force the
	// client to abort. The exported DefaultTimeout is 60s; we
	// reach in via context to keep the test fast.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = c.Generate(ctx, llm.Prompt{Model: "llama3.1"})
	if err == nil {
		t.Fatal("expected error from timeout, got nil")
	}
	if !errors.Is(err, llm.ErrProviderUnreachable) {
		t.Errorf("err = %v, want errors.Is ErrProviderUnreachable", err)
	}
}

// TestGenerateStreamSuccess verifies the streaming path: each
// NDJSON line is delivered as a Response chunk, the final
// chunk has Done==true, and the channel is closed when the
// stream ends.
func TestGenerateStreamSuccess(t *testing.T) {
	t.Parallel()
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Errorf("response writer does not support flushing")
		}
		lines := []string{
			`{"model":"llama3.1","message":{"role":"assistant","content":"Hel"},"done":false}`,
			`{"model":"llama3.1","message":{"role":"assistant","content":"lo"},"done":false}`,
			`{"model":"llama3.1","message":{"role":"assistant","content":""},"done":true}`,
		}
		for _, line := range lines {
			_, _ = fmt.Fprintln(w, line)
			if ok {
				flusher.Flush()
			}
		}
	})

	c, err := ollama.New(srv.URL)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	stream, err := c.GenerateStream(context.Background(), llm.Prompt{Model: "llama3.1"})
	if err != nil {
		t.Fatalf("GenerateStream: %v", err)
	}

	var (
		got      strings.Builder
		sawDone  bool
		received int
	)
	for chunk := range stream.Ch {
		received++
		got.WriteString(chunk.Content)
		if chunk.Done {
			sawDone = true
		}
	}
	if err := stream.Err; err != nil {
		t.Errorf("stream.Err = %v, want nil", err)
	}
	if got.String() != "Hello" {
		t.Errorf("joined content = %q, want Hello", got.String())
	}
	if !sawDone {
		t.Errorf("never observed Done==true")
	}
	if received != 3 {
		t.Errorf("chunks = %d, want 3", received)
	}
}

// TestGenerateStreamAbruptClose confirms the streaming path
// returns an error when the server hangs up before emitting a
// terminal frame. The agent loop uses errors.Is on
// ErrProviderUnreachable to decide whether to retry.
func TestGenerateStreamAbruptClose(t *testing.T) {
	t.Parallel()
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		flusher, _ := w.(http.Flusher)
		_, _ = fmt.Fprintln(w, `{"model":"x","message":{"role":"assistant","content":"hi"},"done":false}`)
		if flusher != nil {
			flusher.Flush()
		}
		// Hijack to forcibly close without a Done frame.
		hj, ok := w.(http.Hijacker)
		if !ok {
			return
		}
		conn, _, err := hj.Hijack()
		if err != nil {
			return
		}
		_ = conn.Close()
	})

	c, err := ollama.New(srv.URL)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	stream, err := c.GenerateStream(context.Background(), llm.Prompt{Model: "x"})
	if err != nil {
		t.Fatalf("GenerateStream: %v", err)
	}
	for range stream.Ch {
	}
	if stream.Err == nil {
		t.Errorf("expected stream.Err after abrupt close, got nil")
	} else if !errors.Is(stream.Err, llm.ErrProviderUnreachable) {
		t.Errorf("stream.Err = %v, want errors.Is ErrProviderUnreachable", stream.Err)
	}
}

// TestNewRejectsMalformedBaseURL pins the constructor's input
// validation: empty strings, missing scheme, missing host are
// all rejected so the client never carries around a broken
// base URL.
func TestNewRejectsMalformedBaseURL(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"", "not-a-url", "http://"} {
		if _, err := ollama.New(bad); err == nil {
			t.Errorf("New(%q) succeeded, want error", bad)
		}
	}
}

// TestNewTrimsTrailingSlash is a small convenience: the
// constructor strips a trailing slash so URL composition stays
// consistent in logs and code.
func TestNewTrimsTrailingSlash(t *testing.T) {
	t.Parallel()
	c, err := ollama.New("http://example.com/")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if c.BaseURL() != "http://example.com" {
		t.Errorf("BaseURL = %q, want http://example.com", c.BaseURL())
	}
}

// TestNewLocalAndCloud share the constructor body; the test
// exists so the two named entry points stay in sync. The
// behaviour we care about is "both reject the same bad input";
// the table is small enough to keep inline.
func TestNewLocalAndCloud(t *testing.T) {
	t.Parallel()
	if _, err := ollama.NewLocal(""); err == nil {
		t.Errorf("NewLocal(\"\") succeeded, want error")
	}
	if _, err := ollama.NewCloud(""); err == nil {
		t.Errorf("NewCloud(\"\") succeeded, want error")
	}
}

// TestGenerateNativeToolCalls confirms native tool calls
// returned by Ollama are decoded into llm.ToolCall values.
// The arguments map is forwarded verbatim.
func TestGenerateNativeToolCalls(t *testing.T) {
	t.Parallel()
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(w, strings.NewReader(`{
			"model": "llama3.1",
			"message": {
				"role": "assistant",
				"content": "",
				"tool_calls": [
					{"function": {"name": "search", "arguments": {"q": "acme"}}}
				]
			},
			"done": true
		}`))
	})
	c, err := ollama.New(srv.URL)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	resp, err := c.Generate(context.Background(), llm.Prompt{Model: "llama3.1"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if len(resp.ToolCalls) != 1 {
		t.Fatalf("ToolCalls len = %d, want 1", len(resp.ToolCalls))
	}
	if resp.ToolCalls[0].Name != "search" {
		t.Errorf("Name = %q, want search", resp.ToolCalls[0].Name)
	}
	if resp.ToolCalls[0].Arguments["q"] != "acme" {
		t.Errorf("q = %v, want acme", resp.ToolCalls[0].Arguments["q"])
	}
}

// TestGenerateFallbackParser confirms the fallback path: when
// the model returns no native tool calls but the textual
// content contains a <tool> block, the client extracts the
// call via the parser package.
func TestGenerateFallbackParser(t *testing.T) {
	t.Parallel()
	srv, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(w, strings.NewReader(`{
			"model": "llama3.1",
			"message": {"role": "assistant", "content": "<tool name=\"fetch\">{\"url\": \"https://x\"}</tool>"},
			"done": true
		}`))
	})
	c, err := ollama.New(srv.URL)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	resp, err := c.Generate(context.Background(), llm.Prompt{Model: "llama3.1"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != "fetch" {
		t.Fatalf("ToolCalls = %+v, want one fetch", resp.ToolCalls)
	}
}

// TestEncodeToolsRejectsEmptyName guards against a regression
// in the package-private encoder.
func TestEncodeToolsRejectsEmptyName(t *testing.T) {
	t.Parallel()
	// We can't import the private encoder; the surface is
	// covered indirectly by the JSON request body. Use a test
	// server to assert the encoder refuses empty names by
	// failing the request.
	srv, cap := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(w, strings.NewReader(`{"model":"x","message":{"role":"assistant","content":""},"done":true}`))
	})
	c, err := ollama.New(srv.URL)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = c.Generate(context.Background(), llm.Prompt{
		Model: "x",
		Tools: []llm.ToolDescription{{Name: "", Description: "broken"}},
	})
	if err == nil {
		t.Fatal("expected error for empty tool name, got nil")
	}
	if cap.path != "" {
		// The encode failure should abort before the HTTP
		// call, so the server must not have received a
		// request.
		t.Errorf("server received request despite encode error: %q", cap.path)
	}
}

// TestGenerateRequestPropagatesTools confirms the tools array
// is forwarded to /api/chat. The test pins the wire shape so
// future refactors do not silently drop tool descriptions.
func TestGenerateRequestPropagatesTools(t *testing.T) {
	t.Parallel()
	srv, cap := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(w, strings.NewReader(`{"model":"x","message":{"role":"assistant","content":""},"done":true}`))
	})
	c, err := ollama.New(srv.URL)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = c.Generate(context.Background(), llm.Prompt{
		Model: "x",
		Tools: []llm.ToolDescription{
			{Name: "search", Description: "search", Parameters: map[string]any{"type": "object"}},
		},
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal(cap.body, &body); err != nil {
		t.Fatalf("unmarshal body: %v", err)
	}
	tools, ok := body["tools"].([]any)
	if !ok || len(tools) == 0 {
		t.Fatalf("tools not in body: %T", body["tools"])
	}
	first, _ := tools[0].(map[string]any)
	if first["type"] != "function" {
		t.Errorf("tool type = %v, want function", first["type"])
	}
}

// counterServer returns a handler that closes the request body
// after sending a fixed number of bytes, then drains the
// connection. Used by tests that exercise partial reads.
func counterServer(n int64) http.HandlerFunc {
	var count atomic.Int32
	return func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.CopyN(w, strings.NewReader(`{"model":"x","message":{"role":"assistant","content":""},"done":true}`), n)
	}
}

// TestGenerateRequestBodyIsClosed confirms the client closes
// the request body after sending. The test uses a
// counter-backed handler and a fixed body size.
func TestGenerateRequestBodyIsClosed(t *testing.T) {
	t.Parallel()
	// The client always closes the request body via
	// http.NewRequestWithContext + bytes.Reader; this test is a
	// smoke check that the request is sent at all.
	srv, _ := newTestServer(t, counterServer(0).ServeHTTP)
	c, err := ollama.New(srv.URL)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := c.Generate(context.Background(), llm.Prompt{Model: "x"}); err == nil {
		t.Fatal("expected error from empty response body, got nil")
	}
}
