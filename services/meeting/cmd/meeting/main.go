package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"kizuna/meeting/internal/config"
	handler "kizuna/meeting/internal/handler/http"
	"kizuna/meeting/internal/livekit"
	"kizuna/meeting/internal/repository"
	"kizuna/meeting/internal/service"
)

func main() {
	// Initialize structured logger
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	// Load and validate environment configuration
	cfg, err := config.Load()
	if err != nil {
		logger.Error("failed to load configuration", slog.String("error", err.Error()))
		os.Exit(1)
	}

	logger.Info("starting Meeting service",
		slog.String("env", cfg.Env),
		slog.String("port", cfg.Port),
	)

	// Initialize database pool
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var repo repository.Repository
	db, err := repository.NewDB(ctx, cfg.DSN())
	if err != nil {
		logger.Warn("database pool initialization warning; falling back to in-memory repository", slog.String("error", err.Error()))
		repo = repository.NewMemoryRepository()
	} else {
		defer db.Close()
		if err := db.EnsureSchema(ctx); err != nil {
			logger.Warn("database schema auto-migration warning", slog.String("error", err.Error()))
		}
		repo = repository.NewPostgresRepository(db.Pool)
	}

	// Initialize LiveKit token provider, room manager, and meeting service
	if cfg.UsingPlaceholderLiveKit() {
		logger.Warn("LiveKit Cloud credentials are using development placeholders; WebRTC media connections will fail until LIVEKIT_URL, LIVEKIT_API_KEY, and LIVEKIT_API_SECRET are set")
	}
	tokenSigner := livekit.NewTokenSigner(cfg.LiveKitAPIKey, cfg.LiveKitSecret, 6*time.Hour)
	roomManager := livekit.NewHTTPClient(cfg.LiveKitURL, tokenSigner, nil)
	meetingService := service.NewMeetingService(repo, tokenSigner, cfg.LiveKitURL, service.WithRoomManager(roomManager))

	// Register routes on standard ServeMux
	router := handler.NewMeetingRouter(logger, meetingService, []byte(cfg.JWTSecret))

	server := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      router,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Listen for shutdown signals
	shutdownChan := make(chan os.Signal, 1)
	signal.Notify(shutdownChan, os.Interrupt, syscall.SIGTERM)

	serverErrors := make(chan error, 1)
	go func() {
		logger.Info("meeting server listening", slog.String("addr", server.Addr))
		serverErrors <- server.ListenAndServe()
	}()

	// Block until signal or fatal error
	select {
	case err := <-serverErrors:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server error", slog.String("error", err.Error()))
			os.Exit(1)
		}
	case sig := <-shutdownChan:
		logger.Info("shutdown signal received", slog.String("signal", sig.String()))

		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer shutdownCancel()

		if err := server.Shutdown(shutdownCtx); err != nil {
			logger.Error("graceful shutdown failed", slog.String("error", err.Error()))
			if closeErr := server.Close(); closeErr != nil {
				logger.Error("failed to forcibly close server", slog.String("error", closeErr.Error()))
			}
		}
		logger.Info("meeting service stopped gracefully")
	}
}
