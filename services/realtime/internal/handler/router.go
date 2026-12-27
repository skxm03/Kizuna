package handler

import (
	"bufio"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"kizuna/realtime/internal/pubsub"
)

type responseWriterInterceptor struct {
	http.ResponseWriter
	statusCode int
}

func (w *responseWriterInterceptor) WriteHeader(code int) {
	w.statusCode = code
	w.ResponseWriter.WriteHeader(code)
}

// Hijack forwards connection hijacking to the underlying ResponseWriter (required by gorilla/websocket).
func (w *responseWriterInterceptor) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, fmt.Errorf("underlying ResponseWriter does not implement http.Hijacker")
	}
	return h.Hijack()
}

// Unwrap exposes the underlying ResponseWriter for http.ResponseController.
func (w *responseWriterInterceptor) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// NewRouter registers health routes on standard http.ServeMux.
func NewRouter(logger *slog.Logger, pinger pubsub.Pinger) http.Handler {
	return NewRouterWithWS(logger, pinger, nil)
}

// NewRouterWithWS registers health probes and WebSocket meeting endpoints.
func NewRouterWithWS(logger *slog.Logger, pinger pubsub.Pinger, wsHandler http.Handler) http.Handler {
	mux := http.NewServeMux()

	healthHandler := NewHealthHandler("realtime", pinger)
	mux.HandleFunc("GET /health", healthHandler.Health)
	mux.HandleFunc("GET /ready", healthHandler.Ready)

	if wsHandler != nil {
		mux.Handle("GET /ws/meetings/{room}", wsHandler)
	}

	// Wrap mux with request logging and panic recovery
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				logger.Error("panic recovered", slog.Any("panic", rec))
				http.Error(w, `{"error":"internal server error"}`, http.StatusInternalServerError)
			}
		}()

		start := time.Now()
		wrapped := &responseWriterInterceptor{ResponseWriter: w, statusCode: http.StatusOK}
		mux.ServeHTTP(wrapped, r)

		logger.Info("http request",
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.Int("status", wrapped.statusCode),
			slog.Duration("duration", time.Since(start)),
			slog.String("remote_addr", r.RemoteAddr),
		)
	})
}
