package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/faucetdb/faucet/internal/connector"
	"github.com/faucetdb/faucet/internal/model"
	"github.com/faucetdb/faucet/internal/server/middleware"
	"github.com/go-chi/chi/v5"
)

const queryTimeoutMessage = "Database operation timed out."

func databaseOperationTimeout(registry *connector.Registry, logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			serviceName := chi.URLParam(r, "serviceName")
			if serviceName == "" {
				next.ServeHTTP(w, r)
				return
			}
			leasedCtx, cfg, release, err := registry.AcquireContext(r.Context(), serviceName)
			if err != nil {
				next.ServeHTTP(w, r)
				return
			}
			defer release()
			timeout := model.EffectiveQueryTimeout(cfg.Timeouts, 0)
			if parentDeadline, ok := leasedCtx.Deadline(); ok {
				if remaining := time.Until(parentDeadline); remaining < timeout {
					timeout = max(remaining, time.Duration(0))
				}
			}
			ctx, cancel := context.WithTimeout(leasedCtx, timeout)
			defer cancel()
			started := time.Now()
			streamingNDJSON := strings.Contains(strings.ToLower(r.Header.Get("Accept")), "application/x-ndjson")
			if streamingNDJSON {
				// Once an NDJSON stream starts, HTTP status and body headers cannot
				// be replaced with a 504. Declare a trailer so clients can detect
				// that a streamed response ended early because its query timed out.
				w.Header().Add("Trailer", "X-Faucet-Query-Status")
			}
			writer := &queryTimeoutWriter{ResponseWriter: w, ctx: ctx}
			next.ServeHTTP(writer, r.WithContext(ctx))
			if ctx.Err() != nil {
				outcome := "cancelled"
				if ctx.Err() == context.DeadlineExceeded {
					outcome = "timed_out"
				}
				if streamingNDJSON && writer.wroteHeader {
					writer.Header().Set("X-Faucet-Query-Status", outcome)
				}
				if logger != nil {
					logger.InfoContext(r.Context(), "database_operation_ended",
						"event", "query_termination", "request_id", middleware.GetRequestID(r.Context()),
						"service_name", serviceName, "effective_timeout_ms", timeout.Milliseconds(),
						"duration_ms", time.Since(started).Milliseconds(), "outcome", outcome)
				}
			}
		})
	}
}

type queryTimeoutWriter struct {
	http.ResponseWriter
	ctx         context.Context
	wroteHeader bool
}

func (w *queryTimeoutWriter) WriteHeader(status int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	if w.ctx.Err() == context.DeadlineExceeded {
		w.ResponseWriter.Header().Set("Content-Type", "application/json")
		w.ResponseWriter.WriteHeader(http.StatusGatewayTimeout)
		_ = json.NewEncoder(w.ResponseWriter).Encode(map[string]interface{}{"error": map[string]interface{}{"code": http.StatusGatewayTimeout, "message": queryTimeoutMessage}})
		return
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *queryTimeoutWriter) Write(body []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	if w.ctx.Err() == context.DeadlineExceeded {
		return len(body), nil
	}
	return w.ResponseWriter.Write(body)
}

func (w *queryTimeoutWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
