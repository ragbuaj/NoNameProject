package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"strings"
	"testing"
	"time"
)

func validEnv() map[string]string {
	return map[string]string{
		"APP_ENV":     "development",
		"DB_HOST":     "localhost",
		"DB_NAME":     "nonameproject",
		"DB_USER":     "app",
		"DB_PASSWORD": "s3cret-value",

		"OIDC_ISSUER_URL": "http://localhost:8180/realms/nonameproject",

		"S3_ENDPOINT":   "http://localhost:9000",
		"S3_BUCKET":     "nonameproject",
		"S3_ACCESS_KEY": "dev-access",
		"S3_SECRET_KEY": "dev-secret-value",
	}
}

func envFrom(m map[string]string) Getenv {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

func noFiles(string) ([]byte, error) { return nil, fs.ErrNotExist }

func TestLoadFrom_Defaults(t *testing.T) {
	cfg, err := LoadFrom(envFrom(validEnv()), noFiles)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Env != EnvDevelopment {
		t.Errorf("Env = %q, want development", cfg.Env)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Errorf("HTTPAddr = %q, want :8080", cfg.HTTPAddr)
	}
	if cfg.ShutdownTimeout != 15*time.Second {
		t.Errorf("ShutdownTimeout = %v, want 15s", cfg.ShutdownTimeout)
	}
	if cfg.DB.Port != 5432 || cfg.DB.SSLMode != "disable" {
		t.Errorf("DB defaults = %d/%q, want 5432/disable", cfg.DB.Port, cfg.DB.SSLMode)
	}
	want := "postgres://app:s3cret-value@localhost:5432/nonameproject?sslmode=disable"
	if got := cfg.DB.URL(); got != want {
		t.Errorf("DB.URL() = %q, want %q", got, want)
	}
}

func TestLoadFrom_Invalid(t *testing.T) {
	tests := []struct {
		name    string
		set     map[string]string
		unset   []string
		wantErr string
	}{
		{name: "missing host", unset: []string{"DB_HOST"}, wantErr: "DB_HOST is required"},
		{name: "missing password", unset: []string{"DB_PASSWORD"}, wantErr: "DB_PASSWORD (or DB_PASSWORD_FILE) is required"},
		{name: "blank value counts as missing", set: map[string]string{"DB_NAME": "   "}, wantErr: "DB_NAME is required"},
		{name: "bad env", set: map[string]string{"APP_ENV": "prod"}, wantErr: "APP_ENV must be"},
		{name: "bad port text", set: map[string]string{"DB_PORT": "abc"}, wantErr: "DB_PORT must be a whole number"},
		{name: "port out of range", set: map[string]string{"DB_PORT": "70000"}, wantErr: "DB_PORT must be between"},
		{name: "bad http addr", set: map[string]string{"HTTP_ADDR": "8080"}, wantErr: "HTTP_ADDR must look like"},
		{name: "bad log level", set: map[string]string{"LOG_LEVEL": "verbose"}, wantErr: "LOG_LEVEL must be"},
		{name: "bad duration", set: map[string]string{"SHUTDOWN_TIMEOUT": "soon"}, wantErr: "SHUTDOWN_TIMEOUT must be a duration"},
		{name: "zero duration", set: map[string]string{"SHUTDOWN_TIMEOUT": "0s"}, wantErr: "SHUTDOWN_TIMEOUT must be positive"},
		{name: "bad sslmode", set: map[string]string{"DB_SSLMODE": "maybe"}, wantErr: "DB_SSLMODE must be"},
		{
			name:    "production without TLS",
			set:     map[string]string{"APP_ENV": "production"},
			wantErr: "DB_SSLMODE=disable is not allowed",
		},
		{
			name:    "secret set twice",
			set:     map[string]string{"DB_PASSWORD_FILE": "/run/secrets/db"},
			wantErr: "set only one of DB_PASSWORD or DB_PASSWORD_FILE",
		},
		{name: "missing env (no silent development default)", unset: []string{"APP_ENV"}, wantErr: "APP_ENV is required"},
		{name: "missing issuer", unset: []string{"OIDC_ISSUER_URL"}, wantErr: "OIDC_ISSUER_URL is required"},
		{name: "issuer not a URL", set: map[string]string{"OIDC_ISSUER_URL": "keycloak"}, wantErr: "OIDC_ISSUER_URL must be an absolute"},
		{name: "jwks with credentials", set: map[string]string{"OIDC_JWKS_URL": "http://u:p@keycloak/certs"}, wantErr: "OIDC_JWKS_URL must be an absolute"},
		{name: "empty client list", set: map[string]string{"OIDC_ALLOWED_CLIENTS": " , "}, wantErr: "OIDC_ALLOWED_CLIENTS must name"},
		{name: "bad bool", set: map[string]string{"AUTH_AUTO_CREATE_USERS": "yes please"}, wantErr: "AUTH_AUTO_CREATE_USERS must be true or false"},
		{
			name:    "production issuer over http",
			set:     map[string]string{"APP_ENV": "production", "DB_SSLMODE": "require"},
			wantErr: "OIDC_ISSUER_URL must use https",
		},
		{
			name: "production with dev-only client",
			set: map[string]string{
				"APP_ENV": "production", "DB_SSLMODE": "require", "OIDC_ISSUER_URL": "https://id.example.com/realms/x",
				"OIDC_ALLOWED_CLIENTS": "nonameproject-web,nonameproject-dev-cli",
			},
			wantErr: "must not include nonameproject-dev-cli",
		},
		{
			name: "staging with auto-created users",
			set: map[string]string{
				"APP_ENV": "staging", "OIDC_ISSUER_URL": "https://id.example.com/realms/x", "AUTH_AUTO_CREATE_USERS": "true",
			},
			wantErr: "AUTH_AUTO_CREATE_USERS is only allowed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := validEnv()
			maps.Copy(env, tt.set)
			for _, k := range tt.unset {
				delete(env, k)
			}

			_, err := LoadFrom(envFrom(env), noFiles)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %q, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestLoadFrom_AuthDefaults(t *testing.T) {
	env := validEnv()
	env["OIDC_ISSUER_URL"] = "http://localhost:8180/realms/nonameproject/"
	cfg, err := LoadFrom(envFrom(env), noFiles)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	a := cfg.Auth
	if a.IssuerURL != "http://localhost:8180/realms/nonameproject" {
		t.Errorf("IssuerURL = %q, want the trailing slash trimmed", a.IssuerURL)
	}
	if a.JWKSURL != "http://localhost:8180/realms/nonameproject/protocol/openid-connect/certs" {
		t.Errorf("JWKSURL = %q", a.JWKSURL)
	}
	if a.Audience != "nonameproject-api" || len(a.Clients) != 1 || a.Clients[0] != "nonameproject-web" || a.AutoCreateUsers {
		t.Errorf("auth defaults = %+v", a)
	}
}

func TestLoadFrom_ReportsAllErrors(t *testing.T) {
	_, err := LoadFrom(envFrom(map[string]string{"APP_ENV": "nope"}), noFiles)
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{"APP_ENV", "DB_HOST", "DB_NAME", "DB_USER", "DB_PASSWORD"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}

func TestLoadFrom_ParseErrorReportedOnce(t *testing.T) {
	env := validEnv()
	env["DB_PORT"] = "abc"
	_, err := LoadFrom(envFrom(env), noFiles)
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "DB_PORT must be between") {
		t.Errorf("unparsable port also reported as out of range: %v", err)
	}
}

func TestLoadFrom_SecretFromFile(t *testing.T) {
	env := validEnv()
	delete(env, "DB_PASSWORD")
	env["DB_PASSWORD_FILE"] = "/run/secrets/db"

	files := map[string]string{"/run/secrets/db": "from-file\n", "/run/secrets/empty": "  \n"}
	readFile := func(name string) ([]byte, error) {
		if v, ok := files[name]; ok {
			return []byte(v), nil
		}
		return nil, fs.ErrNotExist
	}

	cfg, err := LoadFrom(envFrom(env), readFile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := cfg.DB.Password.Reveal(); got != "from-file" {
		t.Errorf("password = %q, want trimmed file content", got)
	}

	env["DB_PASSWORD_FILE"] = "/run/secrets/missing"
	_, err = LoadFrom(envFrom(env), readFile)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing file: error = %v, want it to wrap fs.ErrNotExist", err)
	}

	env["DB_PASSWORD_FILE"] = "/run/secrets/empty"
	_, err = LoadFrom(envFrom(env), readFile)
	if err == nil || !strings.Contains(err.Error(), "is empty") {
		t.Errorf("empty file: error = %v, want it to mention an empty file", err)
	}
}

func TestSecret_NeverPrinted(t *testing.T) {
	cfg, err := LoadFrom(envFrom(validEnv()), noFiles)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, format := range []string{"%v", "%+v", "%#v", "%s"} {
		out := fmt.Sprintf(format, cfg)
		if strings.Contains(out, "s3cret-value") {
			t.Errorf("format %s leaked the password: %s", format, out)
		}
	}

	rawJSON, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("json.Marshal(cfg) error = %v", err)
	}
	if strings.Contains(string(rawJSON), "s3cret-value") || strings.Contains(string(rawJSON), "dev-secret-value") {
		t.Errorf("json.Marshal leaked secret: %s", rawJSON)
	}
	if !strings.Contains(string(rawJSON), `"[redacted]"`) {
		t.Errorf("json.Marshal missing [redacted]: %s", rawJSON)
	}

	textBytes, err := cfg.DB.Password.MarshalText()
	if err != nil || string(textBytes) != "[redacted]" {
		t.Errorf("MarshalText = %q, %v; want [redacted]", textBytes, err)
	}

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	logger.Info("config loaded", slog.Any("password", cfg.DB.Password), slog.Any("cfg", cfg))
	if strings.Contains(logBuf.String(), "s3cret-value") || strings.Contains(logBuf.String(), "dev-secret-value") {
		t.Errorf("slog.JSONHandler leaked secret: %s", logBuf.String())
	}
	if !strings.Contains(logBuf.String(), `[redacted]`) {
		t.Errorf("slog.JSONHandler missing [redacted]: %s", logBuf.String())
	}
}

func validMigrateEnv() map[string]string {
	m := validEnv()
	m["DB_MIGRATE_USER"] = "owner"
	m["DB_MIGRATE_PASSWORD"] = "owner-secret"
	return m
}

func TestLoadMigrateFrom_UsesOwnerAccount(t *testing.T) {
	cfg, err := LoadMigrateFrom(envFrom(validMigrateEnv()), noFiles)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.DB.User != "owner" || cfg.DB.Password.Reveal() != "owner-secret" {
		t.Errorf("DB account = %q, want the migrate owner", cfg.DB.User)
	}
	if cfg.AppUser != "app" || cfg.AppPassword.Reveal() != "s3cret-value" {
		t.Errorf("app login = %q, want DB_USER/DB_PASSWORD", cfg.AppUser)
	}
}

func TestLoadMigrateFrom_Invalid(t *testing.T) {
	tests := []struct {
		name    string
		set     map[string]string
		unset   []string
		wantErr string
	}{
		{"owner missing", nil, []string{"DB_MIGRATE_USER"}, "DB_MIGRATE_USER is required"},
		{"owner password missing", nil, []string{"DB_MIGRATE_PASSWORD"}, "DB_MIGRATE_PASSWORD (or DB_MIGRATE_PASSWORD_FILE) is required"},
		{"app is owner", map[string]string{"DB_USER": "owner"}, nil, "must differ"},
		{"dev needs app password", nil, []string{"DB_PASSWORD"}, "DB_PASSWORD (or DB_PASSWORD_FILE) is required"},
		{"bad env", map[string]string{"APP_ENV": "qa"}, nil, "APP_ENV must be"},
		{"prod without tls", map[string]string{"APP_ENV": "production"}, nil, "DB_SSLMODE=disable is not allowed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := validMigrateEnv()
			maps.Copy(env, tt.set)
			for _, k := range tt.unset {
				delete(env, k)
			}
			_, err := LoadMigrateFrom(envFrom(env), noFiles)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestLoadMigrateFrom_ProductionSkipsAppPassword(t *testing.T) {
	env := validMigrateEnv()
	env["APP_ENV"] = "production"
	env["DB_SSLMODE"] = "verify-full"
	delete(env, "DB_PASSWORD")
	cfg, err := LoadMigrateFrom(envFrom(env), noFiles)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.AppPassword != "" {
		t.Error("production must not read the app password")
	}
}

func TestLoadFrom_Storage(t *testing.T) {
	cfg, err := LoadFrom(envFrom(validEnv()), noFiles)
	if err != nil {
		t.Fatal(err)
	}
	s := cfg.Storage
	if s.Endpoint != "http://localhost:9000" || s.Region != "us-east-1" || !s.PathStyle || s.AutoCreateBucket {
		t.Errorf("defaults = %+v", s)
	}
	if got := fmt.Sprint(s.SecretKey); got != "[redacted]" {
		t.Errorf("secret key prints as %q", got)
	}
	if cfg.WebBaseURL != "http://localhost:5173" {
		t.Errorf("WebBaseURL = %q", cfg.WebBaseURL)
	}
}

func TestLoadFrom_StorageInvalid(t *testing.T) {
	for name, tc := range map[string]struct {
		set  map[string]string
		want string
	}{
		"endpoint missing":   {map[string]string{"S3_ENDPOINT": ""}, "S3_ENDPOINT is required"},
		"secret key missing": {map[string]string{"S3_SECRET_KEY": ""}, "S3_SECRET_KEY"},
		"bad bucket":         {map[string]string{"S3_BUCKET": "Bad_Bucket"}, "S3_BUCKET"},
		"endpoint with user": {map[string]string{"S3_ENDPOINT": "http://u:p@minio:9000"}, "S3_ENDPOINT"},
		"auto create in production": {map[string]string{
			"APP_ENV": "production", "S3_AUTO_CREATE_BUCKET": "true", "DB_SSLMODE": "require",
			"OIDC_ISSUER_URL": "https://sso.example.test/realms/x", "S3_PUBLIC_ENDPOINT": "https://files.example.test",
			"WEB_BASE_URL": "https://app.example.test", "OIDC_ALLOWED_CLIENTS": "nonameproject-web",
		}, "S3_AUTO_CREATE_BUCKET"},
		"public http in production": {map[string]string{
			"APP_ENV": "production", "DB_SSLMODE": "require", "OIDC_ISSUER_URL": "https://sso.example.test/realms/x",
			"S3_PUBLIC_ENDPOINT": "http://files.example.test", "WEB_BASE_URL": "https://app.example.test",
			"OIDC_ALLOWED_CLIENTS": "nonameproject-web",
		}, "S3_PUBLIC_ENDPOINT must use https"},
	} {
		t.Run(name, func(t *testing.T) {
			env := validEnv()
			maps.Copy(env, tc.set)
			_, err := LoadFrom(envFrom(env), noFiles)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestLoadFrom_KeycloakAdmin(t *testing.T) {
	cfg, err := LoadFrom(envFrom(validEnv()), noFiles)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Auth.Admin.URL != "http://localhost:8180" || cfg.Auth.Admin.Realm != "nonameproject" {
		t.Errorf("derived admin defaults = %+v", cfg.Auth.Admin)
	}
	if cfg.Auth.Admin.ClientID != "" || cfg.Auth.Admin.ClientSecret.Reveal() != "" {
		t.Errorf("admin creds should be empty by default")
	}

	env := validEnv()
	env["KEYCLOAK_ADMIN_CLIENT_ID"] = "nonameproject-admin"
	env["KEYCLOAK_ADMIN_CLIENT_SECRET"] = "super-secret"
	cfg, err = LoadFrom(envFrom(env), noFiles)
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(cfg.Auth.Admin.ClientSecret); got != "[redacted]" {
		t.Errorf("admin client secret printed as %q", got)
	}

	// Setting only one of client id / secret fails.
	half := validEnv()
	half["KEYCLOAK_ADMIN_CLIENT_ID"] = "nonameproject-admin"
	if _, err := LoadFrom(envFrom(half), noFiles); err == nil || !strings.Contains(err.Error(), "must be set together") {
		t.Errorf("half creds err = %v, want must be set together", err)
	}
}
