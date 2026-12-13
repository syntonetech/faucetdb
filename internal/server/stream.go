package server

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/faucetdb/faucet/internal/server/middleware"
)

// Keep the existing write timeout as a per-flush bound on active GET streams.
// An absolute request deadline would break the second 30s heartbeat.
type streamWriter struct {
	http.ResponseWriter
	cancel context.CancelFunc
}

func (w streamWriter) Flush() {
	ctl := http.NewResponseController(w.ResponseWriter)
	if err := ctl.Flush(); err != nil {
		w.cancel()
		return
	}
	_ = ctl.SetWriteDeadline(time.Now().Add(60 * time.Second))
}

type deleteWriter struct {
	http.ResponseWriter
	status int
}

func (w *deleteWriter) WriteHeader(code int) { w.status = code; w.ResponseWriter.WriteHeader(code) }

// SDK v1.7 unregisters a legacy session on DELETE, but its non-resumable
// listener also needs request cancellation. Track only live authenticated GETs.
func streamLifecycle(shutdown context.Context, next http.Handler) http.Handler {
	type owner struct {
		key     int64
		session string
	}
	var mu sync.Mutex
	live := map[owner]map[*streamWriter]struct{}{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodDelete {
			next.ServeHTTP(w, r)
			return
		}
		id := owner{middleware.GetPrincipal(r.Context()).KeyID, r.Header.Get("Mcp-Session-Id")}
		if r.Method == http.MethodDelete {
			dw := &deleteWriter{ResponseWriter: w}
			next.ServeHTTP(dw, r)
			if dw.status == http.StatusOK && id.session != "" {
				mu.Lock()
				for sw := range live[id] {
					sw.cancel()
				}
				mu.Unlock()
			}
			return
		}
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		stop := context.AfterFunc(shutdown, cancel)
		defer stop()
		sw := &streamWriter{w, cancel}
		if id.session != "" {
			mu.Lock()
			if live[id] == nil {
				live[id] = make(map[*streamWriter]struct{})
			}
			live[id][sw] = struct{}{}
			mu.Unlock()
			defer func() {
				mu.Lock()
				delete(live[id], sw)
				if len(live[id]) == 0 {
					delete(live, id)
				}
				mu.Unlock()
			}()
		}
		next.ServeHTTP(sw, r.WithContext(ctx))
	})
}
