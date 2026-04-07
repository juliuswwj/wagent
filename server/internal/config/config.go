package config

import (
	"os"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Server   ServerConfig   `yaml:"server"`
	Auth     AuthConfig     `yaml:"auth"`
	Database DatabaseConfig `yaml:"database"`
	Redis    RedisConfig    `yaml:"redis"`
	LLM      []LLMConfig   `yaml:"llm"`
	Files    FilesConfig    `yaml:"files"`
}

type ServerConfig struct {
	Host string `yaml:"host"`
	Port int    `yaml:"port"`
}

type AuthConfig struct {
	Google    GoogleOAuthConfig `yaml:"google"`
	JWTSecret string           `yaml:"jwt_secret"`
	JWTExpiry string           `yaml:"jwt_expiry"` // e.g. "24h"
}

type GoogleOAuthConfig struct {
	ClientID     string `yaml:"client_id"`
	ClientSecret string `yaml:"client_secret"`
	RedirectURL  string `yaml:"redirect_url"`
}

type DatabaseConfig struct {
	Path string `yaml:"path"` // SQLite file path
}

type RedisConfig struct {
	Addr     string `yaml:"addr"`
	Password string `yaml:"password"`
	DB       int    `yaml:"db"`
}

type LLMConfig struct {
	Name    string `yaml:"name"`    // display name
	Type    string `yaml:"type"`    // openai, anthropic, ollama
	BaseURL string `yaml:"base_url"`
	APIKey  string `yaml:"api_key"`
	Model   string `yaml:"model"`
}

type FilesConfig struct {
	Roots []FileRoot `yaml:"roots"` // allowed root directories
}

type FileRoot struct {
	Name string `yaml:"name"` // display name
	Path string `yaml:"path"` // filesystem path
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	cfg.setDefaults()
	return &cfg, nil
}

func (c *Config) setDefaults() {
	if c.Server.Host == "" {
		c.Server.Host = "0.0.0.0"
	}
	if c.Server.Port == 0 {
		c.Server.Port = 8080
	}
	if c.Database.Path == "" {
		c.Database.Path = "wagent.db"
	}
	if c.Redis.Addr == "" {
		c.Redis.Addr = "localhost:6379"
	}
	if c.Auth.JWTExpiry == "" {
		c.Auth.JWTExpiry = "24h"
	}
}
