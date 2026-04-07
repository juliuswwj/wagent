package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad_FullConfig(t *testing.T) {
	content := `
server:
  host: "127.0.0.1"
  port: 9090
auth:
  google:
    client_id: "test-id"
    client_secret: "test-secret"
    redirect_url: "http://localhost/callback"
  jwt_secret: "mysecret"
  jwt_expiry: "12h"
database:
  path: "/tmp/test.db"
redis:
  addr: "redis:6379"
  password: "pass"
  db: 1
llm:
  - name: "GPT"
    type: "openai"
    base_url: "https://api.openai.com"
    api_key: "sk-xxx"
    model: "gpt-4o"
  - name: "Claude"
    type: "anthropic"
    base_url: "https://api.anthropic.com"
    api_key: "sk-ant-xxx"
    model: "claude-sonnet-4-20250514"
files:
  roots:
    - name: "Docs"
      path: "/data/docs"
`
	path := writeTempFile(t, "config-*.yaml", content)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Server.Host != "127.0.0.1" {
		t.Errorf("Server.Host = %q, want %q", cfg.Server.Host, "127.0.0.1")
	}
	if cfg.Server.Port != 9090 {
		t.Errorf("Server.Port = %d, want %d", cfg.Server.Port, 9090)
	}
	if cfg.Auth.Google.ClientID != "test-id" {
		t.Errorf("Auth.Google.ClientID = %q, want %q", cfg.Auth.Google.ClientID, "test-id")
	}
	if cfg.Auth.Google.ClientSecret != "test-secret" {
		t.Errorf("Auth.Google.ClientSecret = %q, want %q", cfg.Auth.Google.ClientSecret, "test-secret")
	}
	if cfg.Auth.JWTSecret != "mysecret" {
		t.Errorf("Auth.JWTSecret = %q, want %q", cfg.Auth.JWTSecret, "mysecret")
	}
	if cfg.Auth.JWTExpiry != "12h" {
		t.Errorf("Auth.JWTExpiry = %q, want %q", cfg.Auth.JWTExpiry, "12h")
	}
	if cfg.Database.Path != "/tmp/test.db" {
		t.Errorf("Database.Path = %q, want %q", cfg.Database.Path, "/tmp/test.db")
	}
	if cfg.Redis.Addr != "redis:6379" {
		t.Errorf("Redis.Addr = %q, want %q", cfg.Redis.Addr, "redis:6379")
	}
	if cfg.Redis.Password != "pass" {
		t.Errorf("Redis.Password = %q, want %q", cfg.Redis.Password, "pass")
	}
	if cfg.Redis.DB != 1 {
		t.Errorf("Redis.DB = %d, want %d", cfg.Redis.DB, 1)
	}
	if len(cfg.LLM) != 2 {
		t.Fatalf("len(LLM) = %d, want 2", len(cfg.LLM))
	}
	if cfg.LLM[0].Name != "GPT" || cfg.LLM[0].Type != "openai" {
		t.Errorf("LLM[0] = %+v", cfg.LLM[0])
	}
	if cfg.LLM[1].Name != "Claude" || cfg.LLM[1].Type != "anthropic" {
		t.Errorf("LLM[1] = %+v", cfg.LLM[1])
	}
	if len(cfg.Files.Roots) != 1 || cfg.Files.Roots[0].Name != "Docs" {
		t.Errorf("Files.Roots = %+v", cfg.Files.Roots)
	}
}

func TestLoad_Defaults(t *testing.T) {
	content := `{}`
	path := writeTempFile(t, "config-empty-*.yaml", content)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Server.Host != "0.0.0.0" {
		t.Errorf("default Host = %q, want %q", cfg.Server.Host, "0.0.0.0")
	}
	if cfg.Server.Port != 8080 {
		t.Errorf("default Port = %d, want %d", cfg.Server.Port, 8080)
	}
	if cfg.Database.Path != "wagent.db" {
		t.Errorf("default Database.Path = %q, want %q", cfg.Database.Path, "wagent.db")
	}
	if cfg.Redis.Addr != "localhost:6379" {
		t.Errorf("default Redis.Addr = %q, want %q", cfg.Redis.Addr, "localhost:6379")
	}
	if cfg.Auth.JWTExpiry != "24h" {
		t.Errorf("default JWTExpiry = %q, want %q", cfg.Auth.JWTExpiry, "24h")
	}
}

func TestLoad_FileNotFound(t *testing.T) {
	_, err := Load("/nonexistent/path/config.yaml")
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestLoad_InvalidYAML(t *testing.T) {
	path := writeTempFile(t, "config-bad-*.yaml", "{{invalid yaml")
	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid YAML")
	}
}

func TestSetDefaults_PartialConfig(t *testing.T) {
	content := `
server:
  host: "192.168.1.1"
database:
  path: "custom.db"
`
	path := writeTempFile(t, "config-partial-*.yaml", content)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	// Specified values preserved
	if cfg.Server.Host != "192.168.1.1" {
		t.Errorf("Host = %q, want %q", cfg.Server.Host, "192.168.1.1")
	}
	if cfg.Database.Path != "custom.db" {
		t.Errorf("Database.Path = %q, want %q", cfg.Database.Path, "custom.db")
	}
	// Unspecified values get defaults
	if cfg.Server.Port != 8080 {
		t.Errorf("Port = %d, want default 8080", cfg.Server.Port)
	}
	if cfg.Redis.Addr != "localhost:6379" {
		t.Errorf("Redis.Addr = %q, want default", cfg.Redis.Addr)
	}
}

func writeTempFile(t *testing.T, pattern, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, pattern)
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}
