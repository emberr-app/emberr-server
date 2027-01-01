package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/emberr-app/emberr-server/internal/api"
	"github.com/emberr-app/emberr-server/internal/auth"
	"github.com/emberr-app/emberr-server/internal/blob"
	"github.com/emberr-app/emberr-server/internal/email"
	"github.com/emberr-app/emberr-server/internal/jobs"
	"github.com/emberr-app/emberr-server/internal/store"
	"github.com/emberr-app/emberr-server/internal/sync"
)

const shutdownTimeout = 10 * time.Second

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	if len(os.Args) > 1 {
		if err := runCommand(os.Args[1:], os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "Error:", err)
			os.Exit(1)
		}
		return
	}

	if err := runServer(); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func runServer() error {
	ctx, stopListeningForSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopListeningForSignals()

	settings, err := loadSettings()
	if err != nil {
		return err
	}

	pool, err := openDatabase(ctx, settings)
	if err != nil {
		return err
	}
	defer pool.Close()
	slog.Info("connected to database")

	if err := store.ApplyMigrations(pool, "migrations"); err != nil {
		return err
	}

	emailProtector := auth.NewEmailProtector(settings.emailEncryptionKey, settings.emailHashKey)
	mailSender := email.NewSMTPSender(settings.smtp)
	emailCodes := auth.NewEmailCodes(pool, mailSender, emailProtector)
	blobStore, err := blob.NewS3Store(ctx, settings.s3)
	if err != nil {
		return err
	}
	router := api.NewRouter(api.Services{
		Database:          pool,
		EmailCodes:        emailCodes,
		Accounts:          auth.NewAccounts(pool, emailCodes, emailProtector, settings.fakeSaltKey),
		Sessions:          auth.NewSessions(pool),
		Waitlist:          auth.NewWaitlist(pool, mailSender, emailProtector),
		RateLimits:        store.NewRateLimitTable(pool),
		Spaces:            sync.NewSpaces(pool, blobStore),
		Media:             sync.NewMedia(pool, blobStore),
		MinimumAppVersion: settings.minimumAppVersion,
		MaxItemBytes:      settings.maxItemBytes,
		ClientIPHeader:    settings.clientIPHeader,
	})

	var databaseBackup *jobs.DatabaseBackup
	if settings.backupsAreOn() {
		databaseBackup, err = newDatabaseBackup(ctx, settings)
		if err != nil {
			return err
		}
	} else {
		slog.Info("database backups are off")
	}

	jobScheduler, err := jobs.StartScheduler(ctx, jobs.NewCleanup(pool, blobStore), jobs.NewTrialEnd(pool, mailSender, emailProtector), databaseBackup)
	if err != nil {
		return err
	}

	server := &http.Server{
		Addr:    net.JoinHostPort("", settings.httpPort),
		Handler: router,
	}

	serverStopped := make(chan error, 1)
	go func() {
		slog.Info("server listening", "address", server.Addr)
		serverStopped <- server.ListenAndServe()
	}()

	select {
	case err := <-serverStopped:
		return fmt.Errorf("serve http: %w", err)
	case <-ctx.Done():
	}

	stopListeningForSignals()
	slog.Info("shutting down")

	shutdownContext, cancelShutdown := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelShutdown()

	if err := jobScheduler.Stop(shutdownContext); err != nil {
		return fmt.Errorf("stop scheduled jobs: %w", err)
	}
	if err := server.Shutdown(shutdownContext); err != nil {
		return fmt.Errorf("shut down http server: %w", err)
	}
	slog.Info("server stopped cleanly")
	return nil
}

func openDatabase(ctx context.Context, settings serverSettings) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, settings.databaseURL())
	if err != nil {
		return nil, fmt.Errorf("configure database pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect to database: %w", err)
	}
	return pool, nil
}
