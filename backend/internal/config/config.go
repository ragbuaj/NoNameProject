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
	"log/slog"
	"net"
	"net/url"
	"os"
	"regexp"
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

// MarshalText masks the value for encoding.TextMarshaler callers.
func (Secret) MarshalText() ([]byte, error) { return []byte("[redacted]"), nil }

// MarshalJSON masks the value so json.Marshal never leaks secrets.
func (Secret) MarshalJSON() ([]byte, error) { return []byte(`"[redacted]"`), nil }

// LogValue masks the value for slog handlers (including slog.JSONHandler).
func (Secret) LogValue() slog.Value { return slog.StringValue("[redacted]") }

// Reveal returns the raw value. Call it only where the secret is used.
func (s Secret) Reveal() string { return string(s) }

// Config is the validated application configuration.
type Config struct {
	Env             Environment
	HTTPAddr        string
	LogLevel        string
	ShutdownTimeout time.Duration
	DB              DBConfig
	Auth            AuthConfig
	Storage         StorageConfig
	// WebBaseURL is the address of the web app, as users reach it. QR labels
	// of assets point to it (docs/lampiran-label.md).
	WebBaseURL string
}

// StorageConfig is the S3-compatible object storage (ADR-0005).
type StorageConfig struct {
	// Endpoint is where the backend reaches the service.
	Endpoint string
	// PublicEndpoint is the address that goes into presigned URLs, as the
	// browser sees it. Empty = Endpoint.
	PublicEndpoint string
	Region         string
	Bucket         string
	AccessKey      Secret
	SecretKey      Secret
	// PathStyle puts the bucket in the URL path (MinIO, SeaweedFS).
	PathStyle bool
	// AutoCreateBucket creates the bucket at startup. Development only.
	AutoCreateBucket bool
}

// AuthConfig says which Keycloak access tokens the API accepts (ADR-0006).
type AuthConfig struct {
	// IssuerURL is the realm URL, exactly as it appears in the "iss" claim
	// (what the browser sees, e.g. http://localhost:8180/realms/nonameproject).
	IssuerURL string
	// Audience must be in the token's "aud" claim.
	Audience string
	// JWKSURL is where the backend fetches the realm's signing keys. It
	// defaults to the Keycloak path under IssuerURL; set it when the backend
	// reaches Keycloak by another address than the browser does.
	JWKSURL string
	// Clients lists the client ids ("azp") whose tokens are accepted.
	Clients []string
	// AutoCreateUsers creates the user account on first login. Development
	// only, until invitations exist (issue #4).
	AutoCreateUsers bool
	// Admin holds optional Keycloak Admin API service-account credentials for
	// provisioning invited users (issue #4). Empty ClientID/ClientSecret means
	// invitations are disabled until configured.
	Admin KeycloakAdminConfig
}

// KeycloakAdminConfig configures the Keycloak Admin REST API client used by
// user invitations (issue #4). Credentials use client_credentials grant on a
// dedicated service account with realm manage-users permission.
type KeycloakAdminConfig struct {
	// URL is the Keycloak server base URL (e.g. http://localhost:8180).
	// Empty defaults to the base URL derived from OIDC_ISSUER_URL.
	URL string
	// Realm is the Keycloak realm name. Empty defaults to the realm parsed
	// from OIDC_ISSUER_URL.
	Realm string
	// ClientID is the confidential service-account client id.
	ClientID string
	// ClientSecret is the service-account client secret (redacted in logs).
	ClientSecret Secret
}

// DevOnlyClient is the realm's password-grant client for local smoke tests.
// It skips MFA and brute-force protection, so staging and production refuse it.
const DevOnlyClient = "nonameproject-dev-cli"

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
		Env: Environment(r.required("APP_ENV")),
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
		Env:             Environment(r.required("APP_ENV")),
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
		Auth: AuthConfig{
			IssuerURL:       strings.TrimRight(r.required("OIDC_ISSUER_URL"), "/"),
			Audience:        r.str("OIDC_AUDIENCE", "nonameproject-api"),
			JWKSURL:         r.str("OIDC_JWKS_URL", ""),
			Clients:         r.list("OIDC_ALLOWED_CLIENTS", []string{"nonameproject-web"}),
			AutoCreateUsers: r.boolean("AUTH_AUTO_CREATE_USERS", false),
			Admin: KeycloakAdminConfig{
				URL:          strings.TrimRight(r.str("KEYCLOAK_ADMIN_URL", ""), "/"),
				Realm:        r.str("KEYCLOAK_ADMIN_REALM", ""),
				ClientID:     r.str("KEYCLOAK_ADMIN_CLIENT_ID", ""),
				ClientSecret: r.optionalSecret("KEYCLOAK_ADMIN_CLIENT_SECRET"),
			},
		},
		Storage: StorageConfig{
			Endpoint:         strings.TrimRight(r.required("S3_ENDPOINT"), "/"),
			PublicEndpoint:   strings.TrimRight(r.str("S3_PUBLIC_ENDPOINT", ""), "/"),
			Region:           r.str("S3_REGION", "us-east-1"),
			Bucket:           r.required("S3_BUCKET"),
			AccessKey:        r.secret("S3_ACCESS_KEY"),
			SecretKey:        r.secret("S3_SECRET_KEY"),
			PathStyle:        r.boolean("S3_PATH_STYLE", true),
			AutoCreateBucket: r.boolean("S3_AUTO_CREATE_BUCKET", false),
		},
		WebBaseURL: strings.TrimRight(r.str("WEB_BASE_URL", "http://localhost:5173"), "/"),
	}
	if cfg.Auth.JWKSURL == "" && cfg.Auth.IssuerURL != "" {
		cfg.Auth.JWKSURL = cfg.Auth.IssuerURL + "/protocol/openid-connect/certs"
	}
	if base, realm, ok := splitKeycloakIssuer(cfg.Auth.IssuerURL); ok {
		if cfg.Auth.Admin.URL == "" {
			cfg.Auth.Admin.URL = base
		}
		if cfg.Auth.Admin.Realm == "" {
			cfg.Auth.Admin.Realm = realm
		}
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
	validateAuth(r, c.Env, c.Auth)
	validateStorage(r, c.Env, c.Storage, c.WebBaseURL)
}

var bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)

func validateStorage(r *reader, env Environment, s StorageConfig, webBase string) {
	for _, u := range []struct{ key, val string }{
		{"S3_ENDPOINT", s.Endpoint},
		{"S3_PUBLIC_ENDPOINT", s.PublicEndpoint},
		{"WEB_BASE_URL", webBase},
	} {
		if u.val == "" {
			continue // empty is either optional or already reported as required
		}
		parsed, err := url.Parse(u.val)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
			parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			r.fail("%s must be an absolute http(s) URL without credentials, query, or fragment, got %q", u.key, u.val)
			continue
		}
		// Browsers use the public endpoint and the web address over the
		// network in staging and production. S3_ENDPOINT may stay on a
		// private network.
		if env != EnvDevelopment && parsed.Scheme != "https" && u.key != "S3_ENDPOINT" {
			r.fail("%s must use https when APP_ENV=%s", u.key, env)
		}
	}
	if s.Bucket != "" && !bucketName.MatchString(s.Bucket) {
		r.fail("S3_BUCKET must be a valid bucket name (3-63 lower-case letters, digits, dots, hyphens), got %q", s.Bucket)
	}
	if s.AutoCreateBucket && env != EnvDevelopment {
		r.fail("S3_AUTO_CREATE_BUCKET is only allowed when APP_ENV=development")
	}
}

func validateAuth(r *reader, env Environment, a AuthConfig) {
	for _, u := range []struct{ key, val string }{
		{"OIDC_ISSUER_URL", a.IssuerURL},
		{"OIDC_JWKS_URL", a.JWKSURL},
	} {
		if u.val == "" {
			continue // already reported as required
		}
		parsed, err := url.Parse(u.val)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
			parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			r.fail("%s must be an absolute http(s) URL without credentials, query, or fragment, got %q", u.key, u.val)
			continue
		}
		if env != EnvDevelopment && parsed.Scheme != "https" {
			r.fail("%s must use https when APP_ENV=%s", u.key, env)
		}
	}

	if a.Audience == "" {
		r.fail("OIDC_AUDIENCE must not be empty")
	}
	if len(a.Clients) == 0 {
		r.fail("OIDC_ALLOWED_CLIENTS must name at least one client")
	}
	if env != EnvDevelopment {
		for _, c := range a.Clients {
			if c == DevOnlyClient {
				r.fail("OIDC_ALLOWED_CLIENTS must not include %s when APP_ENV=%s", DevOnlyClient, env)
			}
		}
		if a.AutoCreateUsers {
			r.fail("AUTH_AUTO_CREATE_USERS is only allowed when APP_ENV=development")
		}
	}
	validateKeycloakAdmin(r, env, a.Admin)
}

func validateKeycloakAdmin(r *reader, env Environment, a KeycloakAdminConfig) {
	if a.URL != "" {
		parsed, err := url.Parse(a.URL)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
			parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			r.fail("KEYCLOAK_ADMIN_URL must be an absolute http(s) URL without credentials, query, or fragment, got %q", a.URL)
		} else if env != EnvDevelopment && parsed.Scheme != "https" {
			r.fail("KEYCLOAK_ADMIN_URL must use https when APP_ENV=%s", env)
		}
	}
	hasID := a.ClientID != ""
	hasSecret := a.ClientSecret.Reveal() != ""
	if hasID != hasSecret {
		r.fail("KEYCLOAK_ADMIN_CLIENT_ID and KEYCLOAK_ADMIN_CLIENT_SECRET (or KEYCLOAK_ADMIN_CLIENT_SECRET_FILE) must be set together")
	}
	if hasID && hasSecret {
		if a.URL == "" {
			r.fail("KEYCLOAK_ADMIN_URL is required when Keycloak admin credentials are set")
		}
		if a.Realm == "" {
			r.fail("KEYCLOAK_ADMIN_REALM is required when Keycloak admin credentials are set")
		}
	}
}

// splitKeycloakIssuer splits "<base>/realms/<realm>" into base and realm.
func splitKeycloakIssuer(issuer string) (string, string, bool) {
	base, realm, ok := strings.Cut(issuer, "/realms/")
	if !ok || base == "" || realm == "" || strings.Contains(realm, "/") {
		return "", "", false
	}
	return base, realm, true
}

func validateEnv(r *reader, env Environment) {
	if env == "" {
		return // reported as required; there is no default, so a forgotten APP_ENV never means development
	}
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

func (r *reader) boolean(key string, def bool) bool {
	v, ok := r.lookup(key)
	if !ok {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		r.fail("%s must be true or false, got %q", key, v)
		return def
	}
	return b
}

// list reads a comma-separated value; blank items are dropped.
func (r *reader) list(key string, def []string) []string {
	v, ok := r.lookup(key)
	if !ok {
		return def
	}
	var out []string
	for item := range strings.SplitSeq(v, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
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

// optionalSecret reads KEY or KEY_FILE if present; unlike secret, absence is
// allowed (used for optional integrations such as Keycloak Admin API).
func (r *reader) optionalSecret(key string) Secret {
	val, hasVal := r.lookup(key)
	path, hasFile := r.lookup(key + "_FILE")

	switch {
	case hasVal && hasFile:
		r.fail("set only one of %s or %s_FILE", key, key)
		return ""
	case hasFile:
		b, err := r.readFile(path)
		if err != nil {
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
		return ""
	}
}
