package httpapi

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/n1x9s/gpb/internal/domain"
)

// One API process. Coalesce bursts: a single invalidation reloads the latest
// authorized snapshot. No user data, object IDs or financial information on the wire.
type subscriptions struct {
	mu        sync.Mutex
	listeners map[chan struct{}]string
}

func (s *subscriptions) subscribe(id string) (chan struct{}, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listeners == nil {
		s.listeners = make(map[chan struct{}]string)
	}
	ch := make(chan struct{}, 1)
	s.listeners[ch] = id
	return ch, func() { s.mu.Lock(); delete(s.listeners, ch); s.mu.Unlock() }
}
func (s *subscriptions) changed(id string, discussion bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch, scope := range s.listeners {
		if scope == id || scope == "" && !discussion {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
	}
}

func (s *Server) events(w http.ResponseWriter, r *http.Request, u domain.User) error {
	if _, ok := s.sessionUser(r); !ok || r.Header.Get("Origin") == "" || !sameOrigin(r) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return nil
	}
	id := r.PathValue("id")
	if id != "" {
		if _, err := s.initiatives.Detail(r.Context(), u, id); err != nil {
			return err
		}
	}
	changes, unsubscribe := s.live.subscribe(id)
	defer unsubscribe()
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return nil
	}
	defer conn.CloseNow()
	ctx := conn.CloseRead(r.Context())
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	// Reconcile changes between the initial GET and subscription, including reconnects.
	select {
	case changes <- struct{}{}:
	default:
	}
	for {
		ping := false
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			ping = true
		case <-changes:
		}
		if _, ok := s.sessionUser(r); !ok {
			return nil
		}
		timeout, cancel := context.WithTimeout(ctx, 5*time.Second)
		if ping {
			err = conn.Ping(timeout)
		} else {
			err = conn.Write(timeout, websocket.MessageText, []byte("refresh"))
		}
		cancel()
		if err != nil {
			return nil
		}
	}
}
