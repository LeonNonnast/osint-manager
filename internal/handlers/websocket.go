// Package handlers — WebSocket chat for case overview.
//
// The chat is read-only in v1: the server sends a mock greeting
// on connect and keeps the socket alive with pings. No client
// messages are processed beyond basic frame reading.
package handlers

import (
	"log"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/gorilla/websocket"
)

// upgrader configures the WebSocket handshake. Same-host origin
// is enforced in v1 because there is no auth layer.
var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     checkSameOrigin,
}

// checkSameOrigin allows only requests whose Origin header
// matches the request Host. In v1 (no auth) this is a minimal
// CSRF-like guard.
func checkSameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // non-browser clients (curl, tests)
	}
	return origin == "http://"+r.Host || origin == "https://"+r.Host
}

// hub manages a set of WebSocket clients scoped by case ID.
type hub struct {
	// clients maps a case ID to the set of connected clients.
	clients map[string]map[*client]bool
	// register receives a newly connected client.
	register chan *client
	// unregister receives a disconnected client.
	unregister chan *client
	// broadcast sends a message to all clients for a case.
	broadcast chan caseMessage
}

// caseMessage carries text and the target case ID.
type caseMessage struct {
	caseID string
	text   string
}

// client represents a single WebSocket connection.
type client struct {
	hub    *hub
	conn   *websocket.Conn
	caseID string
	// send is a buffered channel for outbound messages.
	send chan []byte
}

// newHub creates a running hub. The caller should not use the
// returned value directly; instead, mount the route and let
// connections flow in.
func newHub() *hub {
	h := &hub{
		clients:    make(map[string]map[*client]bool),
		register:   make(chan *client),
		unregister: make(chan *client),
		broadcast:  make(chan caseMessage),
	}
	go h.run()
	return h
}

// run is the hub's select-loop. It must be started once.
func (h *hub) run() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case c := <-h.register:
			if h.clients[c.caseID] == nil {
				h.clients[c.caseID] = make(map[*client]bool)
			}
			h.clients[c.caseID][c] = true
		case c := <-h.unregister:
			if clients, ok := h.clients[c.caseID]; ok {
				if _, ok2 := clients[c]; ok2 {
					delete(clients, c)
					close(c.send)
					if len(clients) == 0 {
						delete(h.clients, c.caseID)
					}
				}
			}
		case m := <-h.broadcast:
			for c := range h.clients[m.caseID] {
				select {
				case c.send <- []byte(m.text):
				default:
					// Client send buffer full; drop and disconnect.
					close(c.send)
					delete(h.clients[m.caseID], c)
					c.conn.Close()
				}
			}
		case <-ticker.C:
			// Ping every client to reap dead connections.
			for _, clients := range h.clients {
				for c := range clients {
					c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
					if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
						delete(clients, c)
						close(c.send)
						c.conn.Close()
					}
				}
			}
		}
	}
}

// writePump pumps messages from the hub to the WebSocket
// connection. Each client gets its own goroutine.
func (c *client) writePump() {
	ticker := time.NewTicker(54 * time.Second)
	defer func() {
		ticker.Stop()
		c.conn.Close()
	}()
	for {
		select {
		case message, ok := <-c.send:
			c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if !ok {
				c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			c.conn.WriteMessage(websocket.TextMessage, message)
		case <-ticker.C:
			c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// readPump reads from the WebSocket to detect client closes.
// In v1 the chat is read-only; client messages are ignored.
func (c *client) readPump() {
	defer func() {
		c.hub.unregister <- c
		c.conn.Close()
	}()
	c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	c.conn.SetPongHandler(func(string) error {
		c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})
	for {
		_, _, err := c.conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				log.Printf("websocket: unexpected close: %v", err)
			}
			break
		}
	}
}

// wsChat is the HTTP handler that upgrades to WebSocket and
// joins the client to the hub for the given case ID.
func (s *Server) wsChat(w http.ResponseWriter, r *http.Request) {
	caseID := chi.URLParam(r, "caseID")
	if caseID == "" {
		http.Error(w, "missing case ID", http.StatusBadRequest)
		return
	}

	// Verify the case exists before opening a socket.
	ctx := r.Context()
	c, err := s.Cases.Get(ctx, caseID)
	if err != nil {
		if wantsHTML(r) {
			http.Error(w, "case not found", http.StatusNotFound)
			return
		}
		writeJSONError(w, http.StatusNotFound, "not_found", "case not found")
		return
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("websocket upgrade failed: %v", err)
		return
	}

	if s.hub == nil {
		s.hub = newHub()
	}

	client := &client{hub: s.hub, conn: conn, caseID: caseID, send: make(chan []byte, 256)}
	client.hub.register <- client

	// Send greeting immediately.
	greeting := "Connected to chat for case: " + c.Title + " (" + caseID + ")"
	client.send <- []byte(greeting)

	go client.writePump()
	go client.readPump()
}
