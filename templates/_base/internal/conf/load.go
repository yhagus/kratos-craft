package conf

import (
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/mail"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/joho/godotenv"
	"gopkg.in/yaml.v3"
)

func Load() (*Config, error) {
	mode, ok := os.LookupEnv("APP_ENV")
	if !ok {
		mode = "development"
	}
	var local map[string]string
	switch mode {
	case "production": // Ignore local credentials.
	case "development", "test":
		file := ".env"
		if mode == "test" {
			file = ".env.test"
		}
		var err error
		local, err = godotenv.Read(file)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("cannot read %s: check permissions and dotenv syntax", file)
		}
	default:
		return nil, errors.New("APP_ENV must be development, test or production")
	}
	data, err := os.ReadFile("configs/config.yaml")
	if err != nil {
		return nil, err
	}
	var defaults map[string]string
	if yaml.Unmarshal(data, &defaults) != nil {
		return nil, errors.New("invalid configs/config.yaml: expected scalar settings")
	}
	lookup := func(key string) string {
		if value, ok := os.LookupEnv(key); ok {
			return value
		}
		if value, ok := local[key]; ok {
			return value
		}
		return defaults[key]
	}
	for _, key := range []string{"JWT_SECRET", "OUTBOX_ENCRYPTION_KEY", "DB_PASSWORD", "SEED_ADMIN_PASSWORD", "SMTP_PASSWORD", "METRICS_TOKEN"} {
		if _, ok := defaults[key]; ok {
			return nil, fmt.Errorf("remove %s from configs/config.yaml and supply it via the environment", key)
		}
	}
	cfg := &Config{
		AppEnv:              mode,
		HttpAddr:            lookup("HTTP_ADDR"),
		LogLevel:            lookup("LOG_LEVEL"),
		JwtSecret:           lookup("JWT_SECRET"),
		OutboxEncryptionKey: lookup("OUTBOX_ENCRYPTION_KEY"),
		RedisAddr:           lookup("REDIS_ADDR"),
		DbAddr:              lookup("DB_ADDR"),
		DbUser:              lookup("DB_USER"),
		DbName:              lookup("DB_NAME"),
		DbSslmode:           lookup("DB_SSLMODE"),
		DbPassword:          lookup("DB_PASSWORD"),
		SeedAdminEmail:      lookup("SEED_ADMIN_EMAIL"),
		SeedAdminPassword:   lookup("SEED_ADMIN_PASSWORD"),
	}
	for key, target := range map[string]*int32{"ACCESS_TOKEN_TTL": &cfg.AccessTokenSeconds, "REFRESH_TOKEN_TTL": &cfg.RefreshTokenSeconds, "SESSION_ABSOLUTE_TTL": &cfg.SessionAbsoluteSeconds, "EMAIL_VERIFICATION_TTL": &cfg.EmailVerificationSeconds, "PASSWORD_RESET_TTL": &cfg.PasswordResetSeconds, "REQUEST_TIMEOUT": &cfg.RequestTimeoutSeconds} {
		*target, err = parseSeconds(lookup(key))
		if err != nil {
			return nil, fmt.Errorf("%s must be a positive whole-second duration", key)
		}
	}
	if err := loadWorker(cfg, lookup); err != nil {
		return nil, err
	}
	cfg.DocsEnabled = mode != "production"
	if value := lookup("DOCS_ENABLED"); value != "" {
		cfg.DocsEnabled, err = strconv.ParseBool(value)
		if err != nil {
			return nil, errors.New("DOCS_ENABLED must be true or false")
		}
	}
	cfg.EmailVerificationEnabled, err = strconv.ParseBool(lookup("EMAIL_VERIFICATION_ENABLED"))
	if err != nil {
		return nil, errors.New("EMAIL_VERIFICATION_ENABLED must be true or false")
	}
	cfg.CsrfEnabled, err = strconv.ParseBool(lookup("CSRF_ENABLED"))
	if err != nil {
		return nil, errors.New("CSRF_ENABLED must be true or false")
	}
	if err := loadSecurity(cfg, lookup); err != nil {
		return nil, err
	}
	if err := loadMail(cfg, lookup); err != nil {
		return nil, err
	}
	if err := loadTelemetry(cfg, lookup); err != nil {
		return nil, err
	}
	addresses := loadTransport(cfg, lookup)
	addresses["REDIS_ADDR"], addresses["DB_ADDR"], addresses["SMTP_ADDR"] = cfg.RedisAddr, cfg.DbAddr, cfg.SmtpAddr
	for key, addr := range addresses {
		_, port, err := net.SplitHostPort(addr)
		if err != nil || port == "" {
			return nil, fmt.Errorf("%s must be a host:port address", key)
		}
		if _, err := strconv.ParseUint(port, 10, 16); err != nil {
			return nil, fmt.Errorf("%s must have a valid port", key)
		}
	}
	var level slog.Level
	if level.UnmarshalText([]byte(cfg.LogLevel)) != nil {
		return nil, errors.New("LOG_LEVEL must be debug, info, warn or error")
	}
	if mode == "development" && cfg.JwtSecret == "" && cfg.OutboxEncryptionKey == "" && cfg.DbPassword == "" {
		return cfg, nil
	}
	if len(strings.TrimSpace(cfg.JwtSecret)) < 32 || placeholder(cfg.JwtSecret) {
		return nil, errors.New("JWT_SECRET requires at least 32 random bytes")
	}
	key, err := hex.DecodeString(cfg.OutboxEncryptionKey)
	if err != nil || len(key) != 32 || placeholder(cfg.OutboxEncryptionKey) || strings.EqualFold(cfg.JwtSecret, cfg.OutboxEncryptionKey) || cfg.JwtSecret == string(key) {
		return nil, errors.New("OUTBOX_ENCRYPTION_KEY requires 32 independent random bytes encoded as hex")
	}
	if len(strings.TrimSpace(cfg.DbPassword)) < 8 || placeholder(cfg.DbPassword) {
		return nil, errors.New("DB_PASSWORD requires a non-default password of at least 8 characters")
	}
	if mode == "production" {
		if err := checkProduction(cfg); err != nil {
			return nil, err
		}
	}
	return cfg, nil
}

// parseSeconds reads a positive whole-second duration such as 15m or 30d.
func parseSeconds(value string) (int32, error) {
	if strings.HasSuffix(value, "d") {
		days, err := strconv.ParseInt(strings.TrimSuffix(value, "d"), 10, 32)
		if err == nil {
			value = fmt.Sprintf("%dh", days*24)
		}
	}
	d, err := time.ParseDuration(value)
	if err != nil || d < time.Second || d%time.Second != 0 || d/time.Second > 1<<31-1 {
		return 0, errors.New("invalid duration")
	}
	return int32(d / time.Second), nil
}

func placeholder(value string) bool {
	normalized := strings.NewReplacer("-", "", "_", "", " ", "").Replace(strings.ToLower(value))
	for _, marker := range []string{"changeme", "replaceme", "placeholder", "yoursecret", "example", "development"} {
		if strings.Contains(normalized, marker) {
			return true
		}
	}
	if len(normalized) < 2 || normalized == "password" || normalized == "postgres" {
		return true
	}
	// Reject repeated fixture values such as a string of zeros or copied hex blocks.
	return strings.Contains((value + value)[1:2*len(value)-1], value)
}

func (cfg *Config) ValidateSeed() error {
	email := strings.TrimSpace(cfg.SeedAdminEmail)
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return errors.New("SEED_ADMIN_EMAIL must be a valid email address")
	}
	n := utf8.RuneCountInString(cfg.SeedAdminPassword)
	if n < 8 || n > 128 || placeholder(cfg.SeedAdminPassword) {
		return errors.New("SEED_ADMIN_PASSWORD requires a non-default password of 8–128 characters")
	}
	return nil
}

// loadWorker reads the background processing settings into cfg.
func loadWorker(cfg *Config, lookup func(string) string) error {
	n, err := strconv.ParseInt(lookup("WORKER_CONCURRENCY"), 10, 32)
	if err != nil || n < 1 || n > 1000 {
		return errors.New("WORKER_CONCURRENCY must be a whole number from 1 to 1000")
	}
	cfg.WorkerConcurrency = int32(n)
	d, err := time.ParseDuration(lookup("OUTBOX_DISPATCH_INTERVAL"))
	if err != nil || d < time.Second || d > time.Hour || d%time.Second != 0 {
		return errors.New("OUTBOX_DISPATCH_INTERVAL must be a whole-second duration from 1s to 1h")
	}
	cfg.OutboxDispatchIntervalSeconds = int32(d / time.Second)
	return nil
}
