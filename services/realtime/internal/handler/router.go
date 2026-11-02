package handler

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/skxm03/kizuna/services/realtime/internal/pubsub"
)

type responseWriterInterceptor struct {
	http.ResponseWriter
	statusCode int
}

func (w *responseWriterInterceptor) WriteHeader(code int) {
	w.statusCode = code
	w.ResponseWriter.WriteHeader(code)
}

// NewRouter registers realtime application routes on standard http.ServeMux.
func NewRouter(logger *slog.Logger, pinger pubsub.Pinger) http.Handler {
	mux := http.NewServeMux()

	healthHandler := NewHealthHandler("realtime", pinger)
	mux.HandleFunc("/health", healthHandler.Health)
	mux.HandleFunc("/ready", healthHandler.Ready)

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

