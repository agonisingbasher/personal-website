package sse

import "sync"

// Hub is only a wake-up signal. Durable payloads and replay cursors live in PostgreSQL.
type Hub struct {
	mu      sync.Mutex
	clients map[string]map[chan struct{}]struct{}
}

func New() *Hub { return &Hub{clients: map[string]map[chan struct{}]struct{}{}} }

func (h *Hub) Subscribe(eventID string) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	h.mu.Lock()
	if h.clients[eventID] == nil {
		h.clients[eventID] = map[chan struct{}]struct{}{}
	}
	h.clients[eventID][ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		if _, ok := h.clients[eventID][ch]; ok {
			delete(h.clients[eventID], ch)
			close(ch)
		}
		h.mu.Unlock()
	}
}

func (h *Hub) Publish(eventID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.clients[eventID] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
