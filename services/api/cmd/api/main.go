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

	"kizuna/api/internal/auth"
	"kizuna/api/internal/config"
	"kizuna/api/internal/email"
	handler "kizuna/api/internal/handler/http"
	"kizuna/api/internal/invitation"
	"kizuna/api/internal/meetingclient"
	"kizuna/api/internal/repository"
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

	logger.Info("starting API service",
		slog.String("env", cfg.Env),
		slog.String("port", cfg.Port),
	)

	// Initialize database pool
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	db, err := repository.NewDB(ctx, cfg.DSN())
	if err != nil {
		if cfg.Env == "production" {
			logger.Error("database pool initialization failed", slog.String("error", err.Error()))
			os.Exit(1)
		}
		logger.Warn("database pool initialization warning", slog.String("error", err.Error()))
	} else {
		defer db.Close()
		if err := db.EnsureSchema(ctx); err != nil {
			if cfg.Env == "production" {
				logger.Error("database schema auto-migration failed", slog.String("error", err.Error()))
				os.Exit(1)
			}
			logger.Warn("database schema auto-migration warning", slog.String("error", err.Error()))
		}
	}

	// Initialize Auth domain modules
	authRepo := repository.NewPostgresAuthRepository(db)
	tokenSigner := auth.NewTokenSigner([]byte(cfg.JWTSecret), 15*time.Minute)
	sessionMgr := auth.NewSessionManager(authRepo, tokenSigner, 10*time.Second, 30*24*time.Hour)
	kaelClient := auth.NewKaelClient(auth.KaelConfig{
		Issuer:       cfg.KaelIssuer,
		ClientID:     cfg.KaelClientID,
		ClientSecret: cfg.KaelClientSecret,
		RedirectURI:  cfg.KaelRedirectURI,
	})
	authHandler := handler.NewAuthHandler(
		sessionMgr,
		kaelClient,
		authRepo,
		tokenSigner,
		cfg.FrontendURL,
		cfg.AllowedOrigin,
		cfg.Env != "development",
	)
	authHandler.SetTrustProxy(cfg.TrustProxy)

	// Periodic cleanup for expired sessions
	cleanupCtx, stopCleanup := context.WithCancel(context.Background())
	defer stopCleanup()
	if db != nil {
		go func() {
			ticker := time.NewTicker(6 * time.Hour)
			defer ticker.Stop()
			for {
				select {
				case <-cleanupCtx.Done():
					return
				case <-ticker.C:
					cctx, ccancel := context.WithTimeout(cleanupCtx, 5*time.Second)
					if err := authRepo.DeleteExpiredSessions(cctx); err != nil {
						logger.Warn("expired session cleanup failed", slog.String("error", err.Error()))
					}
					ccancel()
				}
			}
		}()
	}

	// Initialize Email transport (SMTP when configured, structured Log fallback in dev)
	var emailSender email.Sender
	if cfg.SMTPHost != "" {
		smtpSender, smtpErr := email.NewSMTPSender(email.SMTPConfig{
			Host:     cfg.SMTPHost,
			Port:     cfg.SMTPPort,
			Username: cfg.SMTPUsername,
			Password: cfg.SMTPPassword,
			From:     cfg.SMTPFrom,
			TLSMode:  email.TLSMode(cfg.SMTPTLSMode),
		})
		if smtpErr != nil {
			logger.Error("failed to initialize SMTP sender", slog.String("error", smtpErr.Error()))
			os.Exit(1)
		}
		emailSender = smtpSender
		logger.Info("smtp email sender enabled",
			slog.String("host", cfg.SMTPHost),
			slog.String("port", cfg.SMTPPort),
			slog.String("tls_mode", cfg.SMTPTLSMode),
		)
	} else {
		emailSender = email.NewLogSender(logger)
		logger.Info("smtp not configured; using log email sender")
	}

	invRepo := repository.NewPostgresInvitationRepository(db)
	meetingClient := meetingclient.NewHTTPClient(cfg.MeetingServiceURL, nil)
	invService := invitation.NewService(invRepo, authRepo, meetingClient, emailSender, cfg.FrontendURL, logger)
	invHandler := handler.NewInvitationHandler(logger, invService)

	// Register routes on standard ServeMux
	router := handler.NewRouter(logger, db, authHandler, invHandler)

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
		logger.Info("api server listening", slog.String("addr", server.Addr))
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
		stopCleanup()

		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer shutdownCancel()

		if err := server.Shutdown(shutdownCtx); err != nil {
			logger.Error("graceful shutdown failed", slog.String("error", err.Error()))
			if closeErr := server.Close(); closeErr != nil {
				logger.Error("failed to forcibly close server", slog.String("error", closeErr.Error()))
			}
		}
		// Give in-flight async invitation emails their own drain window before closing PostgreSQL pool.
		drainCtx, drainCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer drainCancel()
		if err := invService.Shutdown(drainCtx); err != nil {
			logger.Warn("invitation async worker drain timed out", slog.String("error", err.Error()))
		}
		logger.Info("api service stopped gracefully")
	}
}
