package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v3"
	"github.com/go-kratos/kratos/v3/transport"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/conf"
	"example.com/starter/internal/data"
	"example.com/starter/internal/mail"
	"example.com/starter/internal/server"
	"example.com/starter/internal/service"
	"example.com/starter/internal/telemetry"
)

// appName names the application in logs and traces.
const appName = "starter"

// Roles selected by the first argument: none runs both, "api" serves requests
// only and "worker" runs background processing only.
const (
	roleAPI    = "api"
	roleWorker = "worker"
)

func main() {
	role, err := parseRole(os.Args[1:])
	if err != nil {
		slog.Error("invalid arguments", "error", err)
		os.Exit(2)
	}
	cfg, err := conf.Load()
	if err != nil {
		logger := slog.Default()
		if os.Getenv("APP_ENV") == "production" {
			logger = newLogger("production", slog.LevelInfo)
		}
		logger.Error("invalid configuration", "error", err)
		os.Exit(1)
	}
	var level slog.Level
	_ = level.UnmarshalText([]byte(cfg.LogLevel)) // Validated by conf.Load.
	logger := newLogger(cfg.AppEnv, level)
	slog.SetDefault(logger)
	if err := run(cfg, logger, role); err != nil {
		logger.Error("server failed", "error", err)
		os.Exit(1)
	}
}

func parseRole(args []string) (string, error) {
	switch {
	case len(args) == 0:
		return "", nil
	case len(args) == 1 && (args[0] == roleAPI || args[0] == roleWorker):
		return args[0], nil
	default:
		return "", fmt.Errorf("usage: server [%s|%s]", roleAPI, roleWorker)
	}
}

func run(cfg *conf.Config, logger *slog.Logger, role string) error {
	logger.Debug("configuration loaded", "role", role)
	pool, err := data.Open(cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	cache := data.OpenRedis(cfg.RedisAddr)
	defer cache.Close()
	health := &service.HealthService{Redis: cache.Ping, Database: pool.PingContext}
	store, err := data.NewStore(pool)
	if err != nil {
		return err
	}
	audit := &biz.Auditor{Store: store, Logger: logger, Context: service.AuditContext}
	auth := &service.AuthService{SecureCookies: cfg.AppEnv == "production", Auth: &biz.AuthUseCase{
		Store: store, Cache: cache, Audit: audit, Secret: []byte(cfg.JwtSecret), RequireVerified: cfg.EmailVerificationEnabled,
		AccessTTL: time.Duration(cfg.AccessTokenSeconds) * time.Second, RefreshTTL: time.Duration(cfg.RefreshTokenSeconds) * time.Second, AbsoluteTTL: time.Duration(cfg.SessionAbsoluteSeconds) * time.Second,
	}}
	auth.Users = biz.UserUsecase{Repo: data.NewUserRepo(store), Auth: auth.Auth, Audit: audit}
	outbox, err := newOutbox(cfg, logger)
	if err != nil {
		return err
	}
	auth.Accounts = biz.AccountUseCase{Store: store, Outbox: outbox, Auth: auth.Auth, Audit: audit, VerifyOnRegister: cfg.EmailVerificationEnabled,
		VerificationTTL: time.Duration(cfg.EmailVerificationSeconds) * time.Second,
		ResetTTL:        time.Duration(cfg.PasswordResetSeconds) * time.Second}
	roles := &service.RoleService{Roles: biz.RoleUseCase{Store: store, Audit: audit}}
	guard := server.NewGuard(cfg, cache)
	tel, err := telemetry.New(context.Background(), appName, cfg.OtlpEndpoint)
	if err != nil {
		return err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), telemetry.ShutdownTimeout)
		defer cancel()
		if err := tel.Shutdown(ctx); err != nil {
			logger.Warn("telemetry flush failed", "error", err)
		}
	}()
	observer := server.NewObserver(cfg, tel.Metrics)
	services := server.Services{Health: health, Auth: auth, Roles: roles}
	var servers []transport.Server
	if role != roleWorker {
		servers = append(servers, server.NewTransports(cfg, services, guard, observer)...)
	}
	if role != roleAPI {
		worker, cleanup := newWorker(cfg, logger, store, outbox, tel.Metrics)
		defer cleanup()
		servers = append(servers, worker)
	}
	app := kratos.New(
		kratos.Name(appName),
		kratos.Logger(logger),
		kratos.Server(servers...),
		kratos.StopTimeout(15*time.Second),
	)
	return app.Run()
}

// newOutbox uses the configured key. Development may run without one; it then
// gets a key for this process only, so its pending mail is unreadable elsewhere.
func newOutbox(cfg *conf.Config, logger *slog.Logger) (*biz.Outbox, error) {
	key, err := hex.DecodeString(cfg.OutboxEncryptionKey)
	if err != nil {
		return nil, errors.New("invalid OUTBOX_ENCRYPTION_KEY")
	}
	if len(key) == 0 {
		logger.Warn("OUTBOX_ENCRYPTION_KEY unset: pending mail will not survive a restart")
		key = make([]byte, 32)
		rand.Read(key)
	}
	return biz.NewOutbox(key)
}

// newWorker wires the outbox dispatcher and queue processor. The returned
// cleanup closes the queue client after the worker stops.
func newWorker(cfg *conf.Config, logger *slog.Logger, store *data.Store, outbox *biz.Outbox, jobs biz.JobRecorder) (*server.Worker, func()) {
	logger = logger.With("component", "worker")
	queue := data.NewQueue(cfg.RedisAddr)
	sender := &mail.SMTPSender{Addr: cfg.SmtpAddr, Username: cfg.SmtpUsername, Password: cfg.SmtpPassword,
		From: cfg.MailFrom, WebAppURL: cfg.WebAppUrl, Links: biz.TokenLinks{Store: store}}
	deliveries := &biz.OutboxWorker{Store: store, Outbox: outbox, Sender: sender, Logger: logger, Jobs: jobs}
	dispatcher := &biz.OutboxDispatcher{Store: store, Queue: queue, Logger: logger,
		Interval: time.Duration(cfg.OutboxDispatchIntervalSeconds) * time.Second}
	processor := data.NewQueueServer(cfg.RedisAddr, int(cfg.WorkerConcurrency), logger, deliveries.Deliver)
	return server.NewWorker(dispatcher, processor), func() { queue.Close() }
}

func newLogger(mode string, level slog.Level) *slog.Logger {
	opts := &slog.HandlerOptions{Level: level, ReplaceAttr: redact}
	var handler slog.Handler = slog.NewTextHandler(os.Stderr, opts)
	if mode == "production" {
		handler = slog.NewJSONHandler(os.Stderr, opts)
	}
	return slog.New(telemetry.LogHandler{Handler: handler}).With("environment", mode)
}

func redact(_ []string, attr slog.Attr) slog.Attr {
	key := strings.ToLower(attr.Key)
	for _, sensitive := range []string{"password", "secret", "token", "authorization", "cookie", "key", "credential", "dsn"} {
		if strings.Contains(key, sensitive) {
			return slog.String(attr.Key, "[REDACTED]")
		}
	}
	return attr
}
