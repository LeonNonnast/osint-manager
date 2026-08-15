// Package ollama — HTTP client. The client speaks the chat API
// (POST /api/chat) for both non-streaming and streaming
// completions. The constructor is split into NewLocal and
// NewCloud so the routing decision (made by the resolver) is
// visible at the call site instead of hidden behind
// configuration flags.
//
// The client is safe for concurrent use; the underlying
// http.Client handles connection pooling. The default timeout
// is 60s for non-streaming calls and zero (no timeout) for
// streaming calls; callers that need stricter limits should
// wrap the context with WithTimeout/WithDeadline.
package ollama

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/leonnonnast/osint-case-manager/internal/llm"
	"github.com/leonnonnast/osint-case-manager/internal/llm/parser"
)

// DefaultBaseURL is the address of a locally running Ollama
// instance. Exported so callers (and tests) can refer to the
// canonical default without duplicating the string.
const DefaultBaseURL = "http://127.0.0.1:11434"

// DefaultTimeout caps the time a non-streaming request can
// spend waiting for Ollama. The value is intentionally
// generous; the agent loop imposes its own deadlines.
const DefaultTimeout = 60 * time.Second

// Client implements llm.Provider against the Ollama HTTP API.
// One Client is bound to a single base URL (local or cloud);
// the resolver decides which one to construct.
type Client struct {
	baseURL string
	http    *http.Client
	parser  *parser.ToolCallParser
}

// NewLocal returns a Client bound to the local Ollama base URL.
// baseURL is required; the constructor trims a trailing slash
// so URL composition is uniform.
func NewLocal(baseURL string) (*Client, error) {
	return New(baseURL)
}

// NewCloud returns a Client bound to the Ollama Cloud base URL.
// The constructor is a thin wrapper around New so the two
// endpoints share the same wiring; it exists primarily so the
// provider factory can name the routing intent at the call
// site.
func NewCloud(baseURL string) (*Client, error) {
	return New(baseURL)
}

// New returns a Client bound to baseURL. The HTTP client uses a
// tuned transport so connection reuse works for the bursty
// traffic the agent loop produces; timeouts are configured at
// the request level (DefaultTimeout for non-streaming, no
// timeout for streaming).
func New(baseURL string) (*Client, error) {
	trimmed := strings.TrimRight(baseURL, "/")
	if trimmed == "" {
		return nil, errors.New("ollama: base url must not be empty")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("ollama: parse base url: %w", err)
	}
	if u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("ollama: base url must include scheme and host, got %q", baseURL)
	}
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:          16,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	return &Client{
		baseURL: trimmed,
		http:    &http.Client{Transport: transport},
		parser:  parser.New(),
	}, nil
}

// BaseURL returns the base URL the client was constructed with.
// Useful for log lines and for the resolver that needs to
// reverse-look-up the destination of a Resolved model.
func (c *Client) BaseURL() string { return c.baseURL }

// Generate issues a non-streaming chat completion. The context
// is honoured: a cancelled context returns promptly with the
// cancellation error wrapped in ErrProviderUnreachable so the
// agent loop can treat it the same as a transport failure.
func (c *Client) Generate(ctx context.Context, prompt llm.Prompt) (llm.Response, error) {
	req, err := toChatRequest(prompt)
	if err != nil {
		return llm.Response{}, err
	}
	req.Stream = false

	body, err := json.Marshal(req)
	if err != nil {
		return llm.Response{}, fmt.Errorf("ollama: marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return llm.Response{}, fmt.Errorf("ollama: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")

	httpResp, err := c.do(httpReq, DefaultTimeout)
	if err != nil {
		return llm.Response{}, err
	}
	defer func() { _ = httpResp.Body.Close() }()

	if httpResp.StatusCode/100 != 2 {
		raw, _ := io.ReadAll(io.LimitReader(httpResp.Body, 4096))
		return llm.Response{}, fmt.Errorf("ollama: chat returned %s: %s", httpResp.Status, strings.TrimSpace(string(raw)))
	}

	var resp chatResponse
	if err := json.NewDecoder(httpResp.Body).Decode(&resp); err != nil {
		return llm.Response{}, fmt.Errorf("%w: decode chat response: %v", llm.ErrInvalidResponse, err)
	}

	out := llm.Response{
		Content: resp.Message.Content,
		Model:   resp.Model,
		Done:    true, // non-streaming responses are always terminal
	}
	for _, tc := range resp.Message.ToolCalls {
		parsed, err := decodeOllamaToolCall(tc)
		if err != nil {
			return llm.Response{}, err
		}
		out.ToolCalls = append(out.ToolCalls, parsed)
	}
	if out.ToolCalls == nil && resp.Message.Content != "" {
		// Fallback: when the model did not produce native tool
		// calls but the textual content contains a recognised
		// block, parse it.
		fallback, err := c.parser.ParseToolCalls(resp.Message.Content)
		if err != nil {
			return llm.Response{}, fmt.Errorf("ollama: parse fallback tool calls: %w", err)
		}
		out.ToolCalls = append(out.ToolCalls, fallback...)
	}
	return out, nil
}

// GenerateStream issues a streaming chat completion. The
// returned *Stream's channel is closed by the implementation
// when Ollama emits a terminal frame (Done==true) or the
// request fails; Err is non-nil only when the stream aborted
// before completion. An abrupt connection close without a
// terminal frame is reported as ErrProviderUnreachable so the
// agent loop can distinguish a partial response from a
// complete one.
//
// The Stream is returned by pointer so the terminal Err field
// is shared between the goroutine and the caller; reading
// Err after the channel is closed is the documented handoff
// point.
func (c *Client) GenerateStream(ctx context.Context, prompt llm.Prompt) (*llm.Stream, error) {
	req, err := toChatRequest(prompt)
	if err != nil {
		return nil, err
	}
	req.Stream = true

	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("ollama: marshal stream request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("ollama: build stream request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/x-ndjson")

	httpResp, err := c.do(httpReq, 0) // streaming: no overall timeout
	if err != nil {
		return nil, err
	}
	if httpResp.StatusCode/100 != 2 {
		raw, _ := io.ReadAll(io.LimitReader(httpResp.Body, 4096))
		_ = httpResp.Body.Close()
		return nil, fmt.Errorf("ollama: stream returned %s: %s", httpResp.Status, strings.TrimSpace(string(raw)))
	}

	out := make(chan llm.Response, 8)
	stream := &llm.Stream{Ch: out}

	go func() {
		defer close(out)
		defer func() { _ = httpResp.Body.Close() }()

		scanner := bufio.NewScanner(httpResp.Body)
		// Allow long tool-call argument payloads. The default
		// 64 KiB buffer is too tight for verbose JSON arguments.
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

		var (
			streamErr error
			seenDone  bool
		)
		for scanner.Scan() {
			line := bytes.TrimSpace(scanner.Bytes())
			if len(line) == 0 {
				continue
			}
			var chunk streamChunk
			if err := json.Unmarshal(line, &chunk); err != nil {
				streamErr = fmt.Errorf("%w: decode stream chunk: %v", llm.ErrInvalidResponse, err)
				break
			}
			resp := llm.Response{
				Content: chunk.Message.Content,
				Model:   chunk.Model,
				Done:    chunk.Done,
			}
			for _, tc := range chunk.Message.ToolCalls {
				parsed, err := decodeOllamaToolCall(tc)
				if err != nil {
					streamErr = err
					break
				}
				resp.ToolCalls = append(resp.ToolCalls, parsed)
			}
			if streamErr != nil {
				break
			}
			out <- resp
			if chunk.Done {
				seenDone = true
				return
			}
		}
		switch {
		case scanner.Err() != nil:
			streamErr = fmt.Errorf("%w: read stream: %v", llm.ErrProviderUnreachable, scanner.Err())
		case streamErr == nil && !seenDone:
			// The server closed the connection without
			// emitting a terminal frame. The agent loop
			// treats that as a transport failure so a
			// partial response cannot be mistaken for a
			// complete one.
			streamErr = fmt.Errorf("%w: stream ended without a terminal frame", llm.ErrProviderUnreachable)
		}
		stream.Err = streamErr
	}()

	return stream, nil
}

// do performs the HTTP request with the supplied per-call
// timeout. A zero timeout means "no timeout"; callers that need
// that behaviour (streaming) pass zero explicitly.
func (c *Client) do(req *http.Request, timeout time.Duration) (*http.Response, error) {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel := context.WithTimeout(req.Context(), timeout)
		defer cancel()
		req = req.WithContext(ctx)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// Wrap transport errors as ErrProviderUnreachable so the
		// agent loop can retry or surface a "Ollama is down"
		// message without having to enumerate the underlying
		// error types.
		return nil, fmt.Errorf("%w: %v", llm.ErrProviderUnreachable, err)
	}
	return resp, nil
}

// decodeOllamaToolCall turns the wire ollamaTool into the
// model-layer llm.ToolCall shape. The arguments are kept as
// the raw JSON document until the agent loop decides how to
// dispatch them; the parser layer is the only place that
// performs JSON-level decoding.
func decodeOllamaToolCall(raw ollamaTool) (llm.ToolCall, error) {
	call := llm.ToolCall{
		Name: raw.Function.Name,
		Raw:  string(raw.Function.Arguments),
	}
	// The wire format guarantees JSON here; a decode error would
	// indicate a server bug. We surface it as ErrInvalidResponse
	// so the agent loop logs and aborts.
	if len(raw.Function.Arguments) == 0 || string(raw.Function.Arguments) == "null" {
		call.Arguments = map[string]any{}
		return call, nil
	}
	if err := json.Unmarshal(raw.Function.Arguments, &call.Arguments); err != nil {
		return llm.ToolCall{}, fmt.Errorf("%w: decode tool call %q: %v", llm.ErrInvalidResponse, raw.Function.Name, err)
	}
	if call.Arguments == nil {
		call.Arguments = map[string]any{}
	}
	return call, nil
}
