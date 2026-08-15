package web

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leonnonnast/osint-case-manager/internal/store"
)

// chatHandlers serves the WebSocket chat endpoint and the rendered
// chat panel. The panel is reused as an htmx partial so it can be
// dropped into the case detail layout without the surrounding base
// chrome.
type chatHandlers struct {
	cases store.CaseStore
	hub   *Hub
	r     *renderer
}

// newChatHandlers wires the chat handlers. The Hub is shared with
// the WebSocket upgrade handler so broadcasts reach every connected
// client for a case.
func newChatHandlers(cases store.CaseStore, hub *Hub, r *renderer) *chatHandlers {
	return &chatHandlers{cases: cases, hub: hub, r: r}
}

// chatPanel renders the chat panel template. The template contains
// the JavaScript that opens the WebSocket; the panel itself is
// static HTML so this handler does no per-request work beyond the
// template render.
func (h *chatHandlers) chatPanel(w http.ResponseWriter, r *http.Request) {
	caseID := chi.URLParam(r, "id")
	if _, err := h.cases.Get(r.Context(), caseID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "could not load case", http.StatusInternalServerError)
		return
	}
	data := struct {
		CaseID string
		WSURL  string
	}{
		CaseID: caseID,
		WSURL:  "/ws/cases/" + caseID + "/chat",
	}
	if isHTMX(r) {
		h.r.renderFragment(w, r, "chat", data)
		return
	}
	h.r.renderFragment(w, r, "chat", data)
}

// wsChat upgrades the HTTP connection to a WebSocket, registers
// the resulting client with the Hub, and seeds it with a synthetic
// greeting message. In v1 the chat is read-only: the server pushes
// one greeting per connection and the client just renders it.
//
// The greeting embeds the case ID and title so the AC-W2 test
// (frame within 5s containing case ID or title) stays stable
// across copy changes.
func (h *chatHandlers) wsChat(w http.ResponseWriter, r *http.Request) {
	caseID := chi.URLParam(r, "caseID")
	c, err := h.cases.Get(r.Context(), caseID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "could not load case", http.StatusInternalServerError)
		return
	}
	conn, err := h.hub.upgrader.Upgrade(w, r, nil)
	if err != nil {
		// Upgrade already wrote an error response if it
		// failed; just log and return.
		log.Printf("web: ws upgrade: %v", err)
		return
	}
	client := &Client{
		hub:           h.hub,
		conn:          conn,
		caseID:        caseID,
		send:          make(chan []byte, 16),
		writeDeadline: 10 * time.Second,
	}
	h.hub.register <- client
	go client.writePump()
	go client.readPump()

	// Seed the conversation with a friendly greeting so the
	// browser has something to show. Broadcast is non-blocking
	// from the caller's perspective, so a missing receiver
	// never holds up the upgrade.
	h.hub.Broadcast(chatMessage{
		Kind:   "system",
		CaseID: caseID,
		Author: "OSINT Case Manager",
		Body:   fmt.Sprintf("Connected to chat for case: %s (%s)", c.Title, caseID),
	})
}
