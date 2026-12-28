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
	"kizuna/meeting/internal/events"
	handler "kizuna/meeting/internal/handler/http"
	"kizuna/meeting/internal/lifecycle"
	"kizuna/meeting/internal/livekit"
	"kizuna/meeting/internal/repository"
	"kizuna/meeting/internal/service"
)

type multiPinger []repository.Pinger

func (m multiPinger) Ping(ctx context.Context) error {
	for _, p := range m {
		if p == nil {
			continue
		}
		if err := p.Ping(ctx); err != nil {
			return err
		}
	}
	return nil
}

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
	var readyPinger repository.Pinger
	db, err := repository.NewDB(ctx, cfg.DSN())
	if err != nil {
		if cfg.Env == "development" {
			logger.Warn("database pool initialization warning; falling back to in-memory repository", slog.String("error", err.Error()))
			repo = repository.NewMemoryRepository()
		} else {
			logger.Error("database connection required outside development", slog.String("error", err.Error()))
			os.Exit(1)
		}
	} else {
		defer db.Close()
		if err := db.Ping(ctx); err != nil {
			if cfg.Env == "development" {
				logger.Warn("database unreachable in development; falling back to in-memory repository", slog.String("error", err.Error()))
				repo = repository.NewMemoryRepository()
			} else {
				logger.Error("database ping failed outside development", slog.String("error", err.Error()))
				os.Exit(1)
			}
		} else {
			if err := db.EnsureSchema(ctx); err != nil {
				if cfg.Env == "development" {
					logger.Warn("database schema auto-migration warning", slog.String("error", err.Error()))
				} else {
					logger.Error("database schema initialization failed", slog.String("error", err.Error()))
					os.Exit(1)
				}
			}
			repo = repository.NewPostgresRepository(db.Pool)
			readyPinger = db
		}
	}

	// Initialize Redis Control Event publisher (graceful no-op fallback in development)
	redisPub := events.NewRedisPublisher(cfg.RedisAddr(), cfg.RedisPassword)
	defer func() {
		if err := redisPub.Close(); err != nil {
			logger.Warn("error closing redis publisher", slog.String("error", err.Error()))
		}
	}()
	var controlPub events.Publisher = redisPub
	var pingers multiPinger
	if readyPinger != nil {
		pingers = append(pingers, readyPinger)
	}
	if err := redisPub.Ping(ctx); err != nil {
		if cfg.Env == "development" {
			logger.Warn("redis unreachable in development; control event fan-out disabled", slog.String("error", err.Error()))
			controlPub = events.NewNoopPublisher()
		} else {
			logger.Error("redis connection required outside development", slog.String("error", err.Error()))
			os.Exit(1)
		}
	} else {
		pingers = append(pingers, redisPub)
	}
	if len(pingers) > 0 {
		readyPinger = pingers
	}

	// Initialize LiveKit token provider (15-min Join Token TTL; LiveKit Cloud auto-refreshes connected sessions),
	// room manager, and meeting service.
	if cfg.UsingPlaceholderLiveKit() {
		logger.Warn("LiveKit Cloud credentials are using development placeholders; WebRTC media connections will fail until LIVEKIT_URL, LIVEKIT_API_KEY, and LIVEKIT_API_SECRET are set")
	}
	tokenSigner := livekit.NewTokenSigner(cfg.LiveKitAPIKey, cfg.LiveKitSecret, 15*time.Minute)
	roomManager := livekit.NewHTTPClient(cfg.LiveKitURL, tokenSigner, nil)
	var webhookVerifier livekit.WebhookVerifier
	if !cfg.UsingPlaceholderLiveKit() {
		webhookVerifier = livekit.NewHMACWebhookVerifier(cfg.LiveKitAPIKey, cfg.LiveKitSecret)
	}
	meetingService := service.NewMeetingService(
		repo,
		tokenSigner,
		cfg.LiveKitURL,
		service.WithRoomManager(roomManager),
		service.WithControlPublisher(controlPub),
		service.WithRealtimeSecret([]byte(cfg.JWTSecret)),
	)

	// Start background lifecycle sweeper (Empty-Room Grace Period + 24h scheduled expiry, ADR 0006)
	sweeperCtx, stopSweeper := context.WithCancel(context.Background())
	sweeperDone := make(chan struct{})
	sweeper := lifecycle.NewSweeper(logger, repo, roomManager, controlPub, lifecycle.SweeperConfig{
		GracePeriod:       cfg.EmptyRoomGracePeriod,
		ScheduledTTL:      cfg.ScheduledMeetingTTL,
		Interval:          cfg.SweeperInterval,
		VerifyWithLiveKit: !cfg.UsingPlaceholderLiveKit(),
	})
	go func() {
		defer close(sweeperDone)
		sweeper.Run(sweeperCtx)
	}()

	// Register routes on standard ServeMux
	router := handler.NewMeetingRouterWithOptions(logger, meetingService, []byte(cfg.JWTSecret), handler.RouterOptions{
		Pinger:          readyPinger,
		WebhookVerifier: webhookVerifier,
	})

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
		stopSweeper()

		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer shutdownCancel()

		if err := server.Shutdown(shutdownCtx); err != nil {
			logger.Error("graceful shutdown failed", slog.String("error", err.Error()))
			if closeErr := server.Close(); closeErr != nil {
				logger.Error("failed to forcibly close server", slog.String("error", closeErr.Error()))
			}
		}
		// Give any in-flight lifecycle sweep its own post-HTTP drain window before deferred db/redis closes.
		drainCtx, drainCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer drainCancel()
		select {
		case <-sweeperDone:
		case <-drainCtx.Done():
			logger.Warn("timed out waiting for lifecycle sweeper to finish")
		}
		logger.Info("meeting service stopped gracefully")
	}
}
