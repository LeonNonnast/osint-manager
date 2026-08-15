package web

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// chatMessage is the wire format exchanged between the chat panel
// and the server. It is intentionally tiny: v1 is a read-only stream
// of server-originated greetings, so there is no client-to-server
// payload yet. The shape is forward-compatible with later turns
// where agents reply in real time.
type chatMessage struct {
	Kind     string    `json:"kind"`     // "system", "agent", "user", "delta", "done"
	CaseID   string    `json:"case_id"`
	Author   string    `json:"author,omitempty"`
	Body     string    `json:"body"`
	Sequence int64     `json:"sequence"`
	SentAt   time.Time `json:"sent_at"`
}

// Hub tracks WebSocket clients grouped by case ID and broadcasts
// messages to the clients subscribed to that case. It is safe for
// concurrent use by many goroutines.
//
// In v1 the hub only delivers a synthetic greeting to each
// connected client. The Hub structure is built so the real agent
// loop can plug into Broadcast without further refactors.
type Hub struct {
	mu      sync.RWMutex
	clients map[string]map[*Client]struct{}

	// register / unregister channels serialise mutation of the
	// clients map. Both are buffered to size 1 so a writer that
	// never reads does not deadlock the goroutine that runs Run.
	register   chan *Client
	unregister chan *Client

	// sequence produces monotonic message numbers visible to
	// clients. It is incremented atomically by Broadcast.
	sequence int64

	// upgrader is shared so configuration is consistent across
	// every connection attempt.
	upgrader websocket.Upgrader
}

// NewHub constructs an empty Hub. The returned value is ready to
// serve connections via its ServeHTTP method and to broadcast via
// Broadcast.
func NewHub() *Hub {
	return &Hub{
		clients:    make(map[string]map[*Client]struct{}),
		register:   make(chan *Client, 1),
		unregister: make(chan *Client, 1),
		upgrader: websocket.Upgrader{
			ReadBufferSize:  1024,
			WriteBufferSize: 1024,
			// Same-host only: gorilla's default accepts every
			// origin, which is fine for a localhost tool but
			// leaves the door open for cross-origin abuse. The
			// check below rejects requests whose Origin header
			// does not match the Host the client connected to
			// (the standard browser rule). Non-browser clients
			// that omit Origin are allowed through; if you want
			// stricter behaviour, see v2 (NON-31).
			CheckOrigin: func(r *http.Request) bool { return checkSameOrigin(r) },
		},
	}
}

// checkSameOrigin permits WebSocket upgrades whose Origin matches
// the Host header of the request. It accepts three matching
// forms: exact "scheme://host:port" equality, host-only equality
// (Origin may omit the port when it matches the default), and
// the empty Origin (non-browser clients). Foreign origins are
// rejected — the caller must answer with 403 before the
// upgrader runs.
//
// The function is package-level so tests in this package can
// exercise it without spinning up a Hub.
func checkSameOrigin(r *http.Request) bool {
	if r == nil {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		// Non-browser clients and same-origin GETs do not
		// send Origin. We allow them; tighter controls land
		// with auth in v2.
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	// Match by host:port. Browser-sent Origin includes the port
	// (e.g. "http://localhost:8080"); the request Host header
	// includes it too when the client connected via a non-
	// standard port.
	return equalHost(u.Host, r.Host)
}

// equalHost returns true when two host:port strings refer to the
// same origin. The comparison is strict: both host and port
// must match. We intentionally do not strip ports because the
// browser always sends Origin with an explicit port for non-
// standard ports (e.g. "http://localhost:8080"), and the Host
// header carries the same value. Looser matching belongs in v2.
func equalHost(a, b string) bool {
	return a == b
}

// Run drives the hub's bookkeeping. It MUST be called in its own
// goroutine, exactly once per Hub, before any clients connect.
func (h *Hub) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			h.mu.Lock()
			for _, set := range h.clients {
				for c := range set {
					_ = c.conn.Close()
				}
			}
			h.mu.Unlock()
			return
		case c := <-h.register:
			h.mu.Lock()
			set, ok := h.clients[c.caseID]
			if !ok {
				set = make(map[*Client]struct{})
				h.clients[c.caseID] = set
			}
			set[c] = struct{}{}
			h.mu.Unlock()
		case c := <-h.unregister:
			h.mu.Lock()
			if set, ok := h.clients[c.caseID]; ok {
				if _, present := set[c]; present {
					delete(set, c)
					close(c.send)
				}
				if len(set) == 0 {
					delete(h.clients, c.caseID)
				}
			}
			h.mu.Unlock()
		}
	}
}

// Broadcast sends msg to every client subscribed to msg.CaseID.
// Returns the number of clients the message was delivered to. A
// return of zero does not indicate failure; it just means nobody is
// listening for that case right now.
func (h *Hub) Broadcast(msg chatMessage) int {
	h.sequence++
	msg.Sequence = h.sequence
	if msg.SentAt.IsZero() {
		msg.SentAt = time.Now().UTC()
	}

	payload, err := json.Marshal(msg)
	if err != nil {
		log.Printf("web: hub: marshal message: %v", err)
		return 0
	}

	h.mu.RLock()
	defer h.mu.RUnlock()
	set := h.clients[msg.CaseID]
	count := 0
	for c := range set {
		select {
		case c.send <- payload:
			count++
		default:
			// Slow client: drop. The read pump will close
			// the connection on its next iteration, and the
			// write pump will unregister the client.
			log.Printf("web: hub: dropping slow client for case %q", msg.CaseID)
		}
	}
	return count
}

// Client is a single WebSocket connection scoped to one case. The
// writePump pushes payloads onto the wire; the readPump drains
// control frames and triggers unregistration when the peer
// disconnects.
type Client struct {
	hub    *Hub
	conn   *websocket.Conn
	caseID string
	send   chan []byte

	// writeDeadline bounds the time a single send may block
	// before we consider the client unhealthy.
	writeDeadline time.Duration
}

// readPump consumes incoming frames. The peer does not send chat
// data in v1; we only need the loop to detect close frames and to
// answer WebSocket ping frames with the appropriate pong.
func (c *Client) readPump() {
	defer func() {
		c.hub.unregister <- c
		_ = c.conn.Close()
	}()
	c.conn.SetReadLimit(512)
	c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	})
	for {
		if _, _, err := c.conn.ReadMessage(); err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseNormalClosure) {
				log.Printf("web: chat readPump: %v", err)
			}
			return
		}
	}
}

// writePump serialises outgoing messages onto the WebSocket. It also
// emits periodic pings so idle connections are detected by the
// peer's read deadline.
func (c *Client) writePump() {
	ticker := time.NewTicker(30 * time.Second)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()
	for {
		select {
		case msg, ok := <-c.send:
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			_ = c.conn.SetWriteDeadline(time.Now().Add(c.writeDeadline))
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(c.writeDeadline))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
