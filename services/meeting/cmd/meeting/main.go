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

	"github.com/skxm03/kizuna/services/meeting/internal/config"
	handler "github.com/skxm03/kizuna/services/meeting/internal/handler/http"
	"github.com/skxm03/kizuna/services/meeting/internal/repository"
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

	db, err := repository.NewDB(ctx, cfg.DSN())
	if err != nil {
		logger.Warn("database pool initialization warning", slog.String("error", err.Error()))
	} else {
		defer db.Close()
	}

	// Register routes on standard ServeMux
	router := handler.NewRouter(logger, db)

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

