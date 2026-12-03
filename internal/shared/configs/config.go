package configs

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// RuntimeModeTenant is the only runtime mode: PostgreSQL-backed, workspace
// scoped, and authenticated with bearer JWTs. The unauthenticated in-memory
// "legacy" mode was removed; configuring it is a startup error.
const RuntimeModeTenant = "tenant"

// Config is a startup snapshot of the application's settings.
type Config struct {
	RuntimeMode string   `mapstructure:"runtime_mode"`
	HTTP        HTTP     `mapstructure:"http"`
	Log         Log      `mapstructure:"log"`
	Database    Database `mapstructure:"database"`
	JWT         JWT      `mapstructure:"jwt"`
}

type HTTP struct {
	Addr string `mapstructure:"addr"`
}

// Database configures the PostgreSQL connection pool.
type Database struct {
	DSN             string        `mapstructure:"dsn"`
	MaxOpenConns    int           `mapstructure:"max_open_conns"`
	MaxIdleConns    int           `mapstructure:"max_idle_conns"`
	ConnMaxLifetime time.Duration `mapstructure:"conn_max_lifetime"`
	ConnMaxIdleTime time.Duration `mapstructure:"conn_max_idle_time"`
}

// JWT configures bearer token verification (and test/operator issuance).
type JWT struct {
	Issuer   string        `mapstructure:"issuer"`
	Audience string        `mapstructure:"audience"`
	Secret   string        `mapstructure:"secret"`
	TTL      time.Duration `mapstructure:"ttl"`
}

// Log configures the zap logger and its optional Loki sink.
type Log struct {
	// Level is one of debug, info, warn, or error.
	Level string `mapstructure:"level"`
	// Format is json or console and applies to standard output only.
	Format string `mapstructure:"format"`
	// Service and Environment are added to every entry as the service and
	// environment fields.
	Service     string `mapstructure:"service"`
	Environment string `mapstructure:"environment"`
	Loki        Loki   `mapstructure:"loki"`
}

// Loki configures pushing log entries to Grafana Loki.
type Loki struct {
	Enabled bool   `mapstructure:"enabled"`
	URL     string `mapstructure:"url"`
	// TenantID is sent as X-Scope-OrgID when set.
	TenantID string `mapstructure:"tenant_id"`
	// Username and Password enable basic auth. Prefer the
	// APP_LOG_LOKI_USERNAME and APP_LOG_LOKI_PASSWORD environment variables.
	Username string `mapstructure:"username"`
	Password string `mapstructure:"password"`
	// Labels are static stream labels. Keep them low-cardinality.
	Labels        map[string]string `mapstructure:"labels"`
	BatchSize     int               `mapstructure:"batch_size"`
	FlushInterval time.Duration     `mapstructure:"flush_interval"`
	Timeout       time.Duration     `mapstructure:"timeout"`
	QueueSize     int               `mapstructure:"queue_size"`
}

// Load reads an optional config.yaml from the working directory. Set
// APP_CONFIG_FILE to require a specific YAML file. Environment variables
// take precedence over file values, while HTTP_ADDR remains supported.
//
// Before that, variables from an optional .env file in the working directory
// are added to the environment without overriding ones already set. Set
// APP_ENV_FILE to require a different dotenv file.
func Load() (Config, error) {
	envFile, required := os.LookupEnv("APP_ENV_FILE")
	if !required || envFile == "" {
		envFile, required = ".env", false
	}
	if err := loadDotEnv(envFile, required); err != nil {
		return Config{}, err
	}

	v := viper.New()
	v.SetDefault("runtime_mode", RuntimeModeTenant)
	v.SetDefault("http.addr", ":3000")
	v.SetDefault("log.level", "info")
	v.SetDefault("log.format", "json")
	v.SetDefault("log.service", "golang-hexagonal-base")
	v.SetDefault("log.environment", "local")
	v.SetDefault("log.loki.enabled", false)
	v.SetDefault("log.loki.url", "")
	v.SetDefault("log.loki.tenant_id", "")
	v.SetDefault("log.loki.username", "")
	v.SetDefault("log.loki.password", "")
	v.SetDefault("log.loki.labels", map[string]string{"app": "golang-hexagonal-base"})
	v.SetDefault("log.loki.batch_size", 100)
	v.SetDefault("log.loki.flush_interval", time.Second)
	v.SetDefault("log.loki.timeout", 5*time.Second)
	v.SetDefault("log.loki.queue_size", 1000)
	v.SetDefault("database.dsn", "")
	v.SetDefault("database.max_open_conns", 25)
	v.SetDefault("database.max_idle_conns", 10)
	v.SetDefault("database.conn_max_lifetime", 5*time.Minute)
	v.SetDefault("database.conn_max_idle_time", time.Minute)
	v.SetDefault("jwt.issuer", "")
	v.SetDefault("jwt.audience", "")
	v.SetDefault("jwt.secret", "")
	v.SetDefault("jwt.ttl", 15*time.Minute)
	v.SetEnvPrefix("APP")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()
	if err := v.BindEnv("http.addr", "APP_HTTP_ADDR", "HTTP_ADDR"); err != nil {
		return Config{}, fmt.Errorf("bind HTTP address: %w", err)
	}

	configFile := os.Getenv("APP_CONFIG_FILE")
	if configFile != "" {
		v.SetConfigFile(configFile)
	} else {
		v.SetConfigName("config")
		v.SetConfigType("yaml")
		v.AddConfigPath(".")
	}
	if err := v.ReadInConfig(); err != nil {
		var missing viper.ConfigFileNotFoundError
		if configFile != "" || !errors.As(err, &missing) {
			return Config{}, fmt.Errorf("read configuration: %w", err)
		}
	}

	var cfg Config
	if err := v.UnmarshalExact(&cfg); err != nil {
		return Config{}, fmt.Errorf("decode configuration: %w", err)
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) validate() error {
	switch c.RuntimeMode {
	case RuntimeModeTenant:
	case "legacy":
		return errors.New("runtime_mode legacy was removed; use tenant with PostgreSQL (see docs/architecture.md)")
	default:
		return errors.New("runtime_mode must be tenant")
	}
	if strings.TrimSpace(c.HTTP.Addr) != c.HTTP.Addr {
		return errors.New("http.addr must not contain surrounding whitespace")
	}
	_, port, err := net.SplitHostPort(c.HTTP.Addr)
	if err != nil {
		return fmt.Errorf("invalid http.addr: %w", err)
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return errors.New("http.addr must include a port from 1 to 65535")
	}
	if err := c.Log.validate(); err != nil {
		return err
	}
	if strings.TrimSpace(c.Database.DSN) == "" {
		return errors.New("CRITICAL CONFIGURATION ERROR: APP_DATABASE_DSN is required")
	}
	if c.Database.MaxOpenConns < 1 || c.Database.MaxIdleConns < 0 || c.Database.MaxIdleConns > c.Database.MaxOpenConns {
		return errors.New("database.max_open_conns must be >= 1 and >= database.max_idle_conns")
	}
	if c.Database.ConnMaxLifetime <= 0 || c.Database.ConnMaxIdleTime <= 0 {
		return errors.New("database.conn_max_lifetime and database.conn_max_idle_time must be positive")
	}
	if c.JWT.Issuer == "" || strings.TrimSpace(c.JWT.Issuer) != c.JWT.Issuer {
		return errors.New("CRITICAL CONFIGURATION ERROR: APP_JWT_ISSUER is required")
	}
	if c.JWT.Audience == "" || strings.TrimSpace(c.JWT.Audience) != c.JWT.Audience {
		return errors.New("CRITICAL CONFIGURATION ERROR: APP_JWT_AUDIENCE is required")
	}
	if len(c.JWT.Secret) < 32 {
		return errors.New("CRITICAL CONFIGURATION ERROR: APP_JWT_SECRET must contain at least 32 bytes")
	}
	if c.JWT.TTL < time.Second || c.JWT.TTL > 30*24*time.Hour {
		return errors.New("jwt.ttl must be between 1s and 720h")
	}
	return nil
}

var labelName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

func (l Log) validate() error {
	switch l.Level {
	case "debug", "info", "warn", "error":
	default:
		return errors.New("log.level must be debug, info, warn, or error")
	}
	if l.Format != "json" && l.Format != "console" {
		return errors.New("log.format must be json or console")
	}
	if strings.TrimSpace(l.Service) == "" || strings.TrimSpace(l.Environment) == "" {
		return errors.New("log.service and log.environment must not be empty")
	}
	if !l.Loki.Enabled {
		return nil
	}
	u, err := url.Parse(l.Loki.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("log.loki.url must be an absolute http or https URL")
	}
	if u.User != nil {
		return errors.New("log.loki.url must not contain credentials; use log.loki.username and log.loki.password")
	}
	if (l.Loki.Username == "") != (l.Loki.Password == "") {
		return errors.New("log.loki.username and log.loki.password must be set together")
	}
	for name, value := range l.Loki.Labels {
		if !labelName.MatchString(name) || name == "level" {
			return fmt.Errorf("log.loki.labels has invalid or reserved name %q", name)
		}
		if value == "" {
			return fmt.Errorf("log.loki.labels.%s must not be empty", name)
		}
	}
	if l.Loki.BatchSize < 1 || l.Loki.BatchSize > 10000 {
		return errors.New("log.loki.batch_size must be from 1 to 10000")
	}
	if l.Loki.QueueSize < l.Loki.BatchSize {
		return errors.New("log.loki.queue_size must be at least log.loki.batch_size")
	}
	if l.Loki.FlushInterval <= 0 || l.Loki.Timeout <= 0 {
		return errors.New("log.loki.flush_interval and log.loki.timeout must be positive")
	}
	return nil
}
