package main

import (
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v3"

	"example.com/starter/internal/biz"
	"example.com/starter/internal/conf"
	"example.com/starter/internal/data"
	"example.com/starter/internal/server"
	"example.com/starter/internal/service"
)

func main() {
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
	if err := run(cfg, logger); err != nil {
		logger.Error("server failed", "error", err)
		os.Exit(1)
	}
}

func run(cfg *conf.Config, logger *slog.Logger) error {
	logger.Debug("configuration loaded")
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
	auth := &service.AuthService{SecureCookies: cfg.AppEnv == "production", Auth: &biz.AuthUseCase{
		Store: store, Cache: cache, Secret: []byte(cfg.JwtSecret), RequireVerified: cfg.EmailVerificationEnabled,
		AccessTTL: time.Duration(cfg.AccessTokenSeconds) * time.Second, RefreshTTL: time.Duration(cfg.RefreshTokenSeconds) * time.Second, AbsoluteTTL: time.Duration(cfg.SessionAbsoluteSeconds) * time.Second,
	}}
	auth.Users = biz.UserUsecase{Repo: data.NewUserRepo(store), Auth: auth.Auth}
	roles := &service.RoleService{Roles: biz.RoleUseCase{Store: store}}
	guard := server.NewGuard(cfg, cache)
	httpServer := server.NewHTTPServer(cfg.HttpAddr, health, auth, roles, cfg.DocsEnabled, guard)
	grpcServer := server.NewGRPCServer(cfg.GrpcAddr, health, auth, roles, guard)
	app := kratos.New(
		kratos.Name("starter"),
		kratos.Logger(logger),
		kratos.Server(httpServer, grpcServer),
		kratos.StopTimeout(15*time.Second),
	)
	return app.Run()
}

func newLogger(mode string, level slog.Level) *slog.Logger {
	opts := &slog.HandlerOptions{Level: level, ReplaceAttr: redact}
	var handler slog.Handler = slog.NewTextHandler(os.Stderr, opts)
	if mode == "production" {
		handler = slog.NewJSONHandler(os.Stderr, opts)
	}
	return slog.New(handler).With("environment", mode)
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
