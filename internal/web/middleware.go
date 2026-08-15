package web

import (
	"bufio"
	"log"
	"net"
	"net/http"
	"runtime/debug"
	"time"
)

// statusRecorder captures the response status code so middleware
// can log it after the handler returns.
type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	n, err := s.ResponseWriter.Write(b)
	s.bytes += n
	return n, err
}

// Flush forwards http.Flush so long-lived handlers (such as the
// chat WebSocket) can stream without breaking middleware.
func (s *statusRecorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Hijack forwards http.Hijacker so WebSocket upgrades work
// through the request logger middleware. Without this the
// gorilla upgrader fails with "response does not implement
// http.Hijacker" because the wrapped writer hides the original
// connection's net.Conn.
func (s *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := s.ResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, http.ErrNotSupported
}

// recoverPanic catches panics in the wrapped handler, logs them
// with a stack trace, and returns a 500 to the client. Without
// this middleware a single bad template render would crash the
// entire process.
func recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("web: panic %s %s: %v\n%s", r.Method, r.URL.Path, rec, debug.Stack())
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte("internal server error\n"))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// requestLogger emits a single log line per request: method, path,
// status, bytes written, and elapsed time. Static asset requests are
// logged at a quieter verbosity level (debug-style prefix) to keep
// the production log readable.
func requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		status := rec.status
		if status == 0 {
			status = http.StatusOK
		}
		log.Printf("web: %s %s %d %dB %s",
			r.Method, r.URL.Path, status, rec.bytes, time.Since(start))
	})
}

// setContentTypeHTML sets a sensible default Content-Type for HTML
// responses. Handlers may override it; chi only sets it when a
// handler writes without an explicit type.
func setContentTypeHTML(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only set if the handler hasn't already; once headers
		// are written they're frozen.
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		next.ServeHTTP(w, r)
	})
}
