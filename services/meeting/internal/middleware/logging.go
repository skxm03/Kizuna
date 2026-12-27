package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

const requestIDContextKey contextKey = "kizuna.http.request_id"

type responseWriterInterceptor struct {
	http.ResponseWriter
	statusCode int
}

func (w *responseWriterInterceptor) WriteHeader(code int) {
	w.statusCode = code
	w.ResponseWriter.WriteHeader(code)
}

// RequestIDFromContext returns the correlation ID attached to the request context.
func RequestIDFromContext(ctx context.Context) string {
	if val, ok := ctx.Value(requestIDContextKey).(string); ok {
		return val
	}
	return ""
}

func resolveRequestID(r *http.Request) string {
	incoming := strings.TrimSpace(r.Header.Get("X-Request-ID"))
	if len(incoming) > 0 && len(incoming) <= 64 && isSafeRequestID(incoming) {
		return incoming
	}
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "req-fallback"
	}
	return hex.EncodeToString(buf[:])
}

func isSafeRequestID(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlnum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !isAlnum && c != '-' && c != '_' && c != '.' {
			return false
		}
	}
	return true
}

// RequestLogger ensures every request has an X-Request-ID and logs structured slog entries.
func RequestLogger(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			reqID := resolveRequestID(r)
			w.Header().Set("X-Request-ID", reqID)

			ctx := context.WithValue(r.Context(), requestIDContextKey, reqID)
			r = r.WithContext(ctx)

			wrapped := &responseWriterInterceptor{ResponseWriter: w, statusCode: http.StatusOK}
			next.ServeHTTP(wrapped, r)

			duration := time.Since(start)
			logger.Info("http request",
				slog.String("request_id", reqID),
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", wrapped.statusCode),
				slog.Duration("duration", duration),
				slog.String("remote_addr", r.RemoteAddr),
			)
		})
	}
}

// Recoverer recovers from panics in HTTP handlers, logs them, and returns a JSON error envelope.
func Recoverer(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					reqID := RequestIDFromContext(r.Context())
					logger.Error("panic recovered",
						slog.String("request_id", reqID),
						slog.Any("panic", rec),
					)
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusInternalServerError)
					payload := map[string]string{
						"error":   "internal_error",
						"message": "internal server error",
					}
					if reqID != "" {
						payload["request_id"] = reqID
					}
					_ = json.NewEncoder(w).Encode(payload)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}
