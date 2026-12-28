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

	"kizuna/realtime/internal/chat"
	"kizuna/realtime/internal/config"
	"kizuna/realtime/internal/handler"
	"kizuna/realtime/internal/hub"
	"kizuna/realtime/internal/pubsub"
	ws "kizuna/realtime/internal/transport/websocket"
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

	logger.Info("starting Realtime service",
		slog.String("env", cfg.Env),
		slog.String("port", cfg.Port),
	)

	// Initialize Redis client with graceful in-memory fallback in development
	redisClient := pubsub.NewClient(cfg.RedisAddr(), cfg.RedisPassword)
	defer func() {
		if err := redisClient.Close(); err != nil {
			logger.Warn("error closing redis client", slog.String("error", err.Error()))
		}
	}()

	var broadcaster pubsub.Broadcaster = redisClient
	var readyPinger pubsub.Pinger = redisClient
	pingCtx, pingCancel := context.WithTimeout(context.Background(), 3*time.Second)
	if err := redisClient.Ping(pingCtx); err != nil {
		if cfg.Env == "development" {
			logger.Warn("redis unreachable in development; falling back to in-memory broadcaster", slog.String("error", err.Error()))
			broadcaster = pubsub.NewMemoryBroadcaster()
			readyPinger = nil
		} else {
			logger.Error("redis connection required outside development", slog.String("error", err.Error()))
			pingCancel()
			os.Exit(1)
		}
	}
	pingCancel()

	// Wire chat service, room hub, and WebSocket transport
	roomHub := hub.NewRoomHub(logger, broadcaster)
	chatSvc := chat.NewService(broadcaster)
	wsServer := ws.NewServer(logger, roomHub, chatSvc, []byte(cfg.JWTSecret), cfg.AllowedOrigin)

	// Register routes on standard ServeMux
	router := handler.NewRouterWithWS(logger, readyPinger, wsServer)

	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// Listen for shutdown signals
	shutdownChan := make(chan os.Signal, 1)
	signal.Notify(shutdownChan, os.Interrupt, syscall.SIGTERM)

	serverErrors := make(chan error, 1)
	go func() {
		logger.Info("realtime server listening", slog.String("addr", server.Addr))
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
		// Signal all active WebSocket clients (1001 Going Away) and wait for writePumps to flush Close frames.
		roomHub.Shutdown()
		drainCtx, drainCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer drainCancel()
		if err := wsServer.Wait(drainCtx); err != nil {
			logger.Warn("timed out waiting for websocket pumps to drain")
		}
		logger.Info("realtime service stopped gracefully")
	}
}
