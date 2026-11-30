// Package config reads all application settings from the environment in one
// place and validates them, so the process fails at startup instead of later.
//
// Plain settings (ports, hosts, timeouts) come from regular variables.
// Secrets (passwords) come from separate variables, or from a file named by
// the matching *_FILE variable, and are never printed.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Environment names the deployment stage the process runs in.
type Environment string

const (
	EnvDevelopment Environment = "development"
	EnvStaging     Environment = "staging"
	EnvProduction  Environment = "production"
)

// Secret holds a sensitive value. It prints as a mask so it cannot leak
// through logs or error messages by accident.
type Secret string

// String masks the value.
func (Secret) String() string { return "[redacted]" }

// GoString masks the value for %#v.
func (Secret) GoString() string { return "[redacted]" }

// Reveal returns the raw value. Call it only where the secret is used.
func (s Secret) Reveal() string { return string(s) }

// Config is the validated application configuration.
type Config struct {
	Env             Environment
	HTTPAddr        string
	LogLevel        string
	ShutdownTimeout time.Duration
	DB              DBConfig
}

// DBConfig describes the PostgreSQL connection.
type DBConfig struct {
	Host     string
	Port     int
	Name     string
	User     string
	Password Secret
	SSLMode  string
}

// URL builds the pgx connection string. It contains the password, so never log it.
func (d DBConfig) URL() string {
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(d.User, d.Password.Reveal()),
		Host:     net.JoinHostPort(d.Host, strconv.Itoa(d.Port)),
		Path:     "/" + d.Name,
		RawQuery: url.Values{"sslmode": {d.SSLMode}}.Encode(),
	}
	return u.String()
}

// MigrateConfig is what cmd/migrate needs. DB is the owner account that runs
// DDL (DB_MIGRATE_USER, DB_MIGRATE_PASSWORD). AppUser and AppPassword are the
// application's own login (DB_USER, DB_PASSWORD); in development the migrate
// command creates that login so a fresh database works out of the box.
type MigrateConfig struct {
	Env         Environment
	DB          DBConfig
	AppUser     string
	AppPassword Secret
}

// LoadMigrate reads the migration settings from the process environment.
func LoadMigrate() (MigrateConfig, error) {
	return LoadMigrateFrom(os.LookupEnv, os.ReadFile)
}

// LoadMigrateFrom reads and validates the migration settings.
func LoadMigrateFrom(getenv Getenv, readFile ReadFile) (MigrateConfig, error) {
	r := reader{getenv: getenv, readFile: readFile}

	cfg := MigrateConfig{
		Env: Environment(r.str("APP_ENV", string(EnvDevelopment))),
		DB: DBConfig{
			Host:     r.required("DB_HOST"),
			Port:     r.integer("DB_PORT", 5432),
			Name:     r.required("DB_NAME"),
			User:     r.required("DB_MIGRATE_USER"),
			Password: r.secret("DB_MIGRATE_PASSWORD"),
			SSLMode:  r.str("DB_SSLMODE", "disable"),
		},
		AppUser: r.str("DB_USER", ""),
	}
	// Only development creates the app login, so only it needs the password.
	if cfg.Env == EnvDevelopment {
		cfg.AppUser = r.required("DB_USER")
		cfg.AppPassword = r.secret("DB_PASSWORD")
	}

	validateEnv(&r, cfg.Env)
	validateDB(&r, cfg.Env, cfg.DB)
	if cfg.AppUser != "" && cfg.AppUser == cfg.DB.User {
		r.fail("DB_USER and DB_MIGRATE_USER must differ: the app must not log in as the table owner")
	}

	if len(r.errs) > 0 {
		return MigrateConfig{}, fmt.Errorf("invalid configuration: %w", errors.Join(r.errs...))
	}
	return cfg, nil
}

// Getenv looks up one variable; os.LookupEnv fits this signature.
type Getenv func(key string) (string, bool)

// ReadFile reads a secret file; os.ReadFile fits this signature.
type ReadFile func(name string) ([]byte, error)

// Load reads the configuration from the process environment.
func Load() (Config, error) {
	return LoadFrom(os.LookupEnv, os.ReadFile)
}

// LoadFrom reads and validates the configuration from the given sources.
// It reports every problem at once, not just the first.
func LoadFrom(getenv Getenv, readFile ReadFile) (Config, error) {
	r := reader{getenv: getenv, readFile: readFile}

	cfg := Config{
		Env:             Environment(r.str("APP_ENV", string(EnvDevelopment))),
		HTTPAddr:        r.str("HTTP_ADDR", ":8080"),
		LogLevel:        strings.ToLower(r.str("LOG_LEVEL", "info")),
		ShutdownTimeout: r.duration("SHUTDOWN_TIMEOUT", 15*time.Second),
		DB: DBConfig{
			Host:     r.required("DB_HOST"),
			Port:     r.integer("DB_PORT", 5432),
			Name:     r.required("DB_NAME"),
			User:     r.required("DB_USER"),
			Password: r.secret("DB_PASSWORD"),
			SSLMode:  r.str("DB_SSLMODE", "disable"),
		},
	}

	cfg.validate(&r)
	if len(r.errs) > 0 {
		return Config{}, fmt.Errorf("invalid configuration: %w", errors.Join(r.errs...))
	}
	return cfg, nil
}

func (c Config) validate(r *reader) {
	validateEnv(r, c.Env)

	if _, port, err := net.SplitHostPort(c.HTTPAddr); err != nil || port == "" {
		r.fail("HTTP_ADDR must look like host:port or :port, got %q", c.HTTPAddr)
	}

	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		r.fail("LOG_LEVEL must be debug, info, warn, or error, got %q", c.LogLevel)
	}

	if c.ShutdownTimeout <= 0 {
		r.fail("SHUTDOWN_TIMEOUT must be positive")
	}

	validateDB(r, c.Env, c.DB)
}

func validateEnv(r *reader, env Environment) {
	switch env {
	case EnvDevelopment, EnvStaging, EnvProduction:
	default:
		r.fail("APP_ENV must be development, staging, or production, got %q", env)
	}
}

func validateDB(r *reader, env Environment, db DBConfig) {
	if db.Port < 1 || db.Port > 65535 {
		r.fail("DB_PORT must be between 1 and 65535, got %d", db.Port)
	}

	switch db.SSLMode {
	case "disable", "require", "verify-ca", "verify-full":
	default:
		r.fail("DB_SSLMODE must be disable, require, verify-ca, or verify-full, got %q", db.SSLMode)
	}

	if env == EnvProduction && db.SSLMode == "disable" {
		r.fail("DB_SSLMODE=disable is not allowed when APP_ENV=production")
	}
}

type reader struct {
	getenv   Getenv
	readFile ReadFile
	errs     []error
}

func (r *reader) fail(format string, args ...any) {
	r.errs = append(r.errs, fmt.Errorf(format, args...))
}

func (r *reader) lookup(key string) (string, bool) {
	v, ok := r.getenv(key)
	v = strings.TrimSpace(v)
	return v, ok && v != ""
}

func (r *reader) str(key, def string) string {
	if v, ok := r.lookup(key); ok {
		return v
	}
	return def
}

func (r *reader) required(key string) string {
	v, ok := r.lookup(key)
	if !ok {
		r.fail("%s is required", key)
	}
	return v
}

func (r *reader) integer(key string, def int) int {
	v, ok := r.lookup(key)
	if !ok {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		r.fail("%s must be a whole number, got %q", key, v)
		return def // keep range checks from reporting the same mistake twice
	}
	return n
}

func (r *reader) duration(key string, def time.Duration) time.Duration {
	v, ok := r.lookup(key)
	if !ok {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		r.fail("%s must be a duration such as 15s or 1m, got %q", key, v)
		return def
	}
	return d
}

// secret reads KEY, or the file named by KEY_FILE (Docker/Kubernetes secrets).
// Setting both is an error so it is always clear which one is used.
func (r *reader) secret(key string) Secret {
	val, hasVal := r.lookup(key)
	path, hasFile := r.lookup(key + "_FILE")

	switch {
	case hasVal && hasFile:
		r.fail("set only one of %s or %s_FILE", key, key)
		return ""
	case hasFile:
		b, err := r.readFile(path)
		if err != nil {
			// The path is not secret, but the file content is; never echo it.
			r.fail("%s_FILE: cannot read %q: %w", key, path, err)
			return ""
		}
		v := strings.TrimSpace(string(b))
		if v == "" {
			r.fail("%s_FILE: file %q is empty", key, path)
		}
		return Secret(v)
	case hasVal:
		return Secret(val)
	default:
		r.fail("%s (or %s_FILE) is required", key, key)
		return ""
	}
}
