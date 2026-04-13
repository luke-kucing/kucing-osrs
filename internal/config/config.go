package config

import (
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config holds all application configuration.
type Config struct {
	Database DatabaseConfig `yaml:"database"`
	App     AppConfig      `yaml:"app"`
	Scrapers ScrapersConfig `yaml:"scrapers"`
	LLM     LLMConfig      `yaml:"llm"`
	News    NewsConfig     `yaml:"news"`
}

// DatabaseConfig holds Postgres connection settings.
type DatabaseConfig struct {
	URL            string `yaml:"url"`
	MaxOpenConns   int    `yaml:"max_open_conns"`
	MaxIdleConns   int    `yaml:"max_idle_conns"`
	ConnMaxLifetime int   `yaml:"conn_max_lifetime"` // seconds
}

// AppConfig holds application server settings.
type AppConfig struct {
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	LogLevel string `yaml:"log_level"`
}

// ScrapersConfig holds scraper interval and URL settings.
type ScrapersConfig struct {
	PriceInterval int    `yaml:"price_interval"` // seconds
	NewsInterval  int    `yaml:"news_interval"`  // seconds
	GEAPIURL      string `yaml:"ge_api_url"`
}

// LLMConfig holds LLM provider settings.
type LLMConfig struct {
	Provider string `yaml:"provider"` // openai, anthropic, google, azure, ollama, openrouter, groq
	Model    string `yaml:"model"`
	APIKey   string `yaml:"api_key"`
	BaseURL  string `yaml:"base_url"` // for proxies like openrouter, ollama
	Timeout  int    `yaml:"timeout"`  // seconds
}

// NewsConfig holds news source settings.
type NewsConfig struct {
	RSSURLs []string `yaml:"rss_urls"`
}

// Load reads config.yaml and environment variables.
// Environment variables override config file values.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	// Expand environment variable placeholders ${VAR} or ${VAR:-default}
	expanded := expandEnv(string(data))

	var cfg Config
	if err := yaml.Unmarshal([]byte(expanded), &cfg); err != nil {
		return nil, err
	}

	// Apply defaults
	if cfg.Database.MaxOpenConns == 0 {
		cfg.Database.MaxOpenConns = 25
	}
	if cfg.Database.MaxIdleConns == 0 {
		cfg.Database.MaxIdleConns = 5
	}
	if cfg.Database.ConnMaxLifetime == 0 {
		cfg.Database.ConnMaxLifetime = 300
	}
	if cfg.App.Port == 0 {
		cfg.App.Port = 8080
	}
	if cfg.App.Host == "" {
		cfg.App.Host = "0.0.0.0"
	}
	if cfg.App.LogLevel == "" {
		cfg.App.LogLevel = "info"
	}
	if cfg.Scrapers.PriceInterval == 0 {
		cfg.Scrapers.PriceInterval = 300
	}
	if cfg.Scrapers.NewsInterval == 0 {
		cfg.Scrapers.NewsInterval = 1800
	}
	if cfg.Scrapers.GEAPIURL == "" {
		cfg.Scrapers.GEAPIURL = "https://prices.runescape.wiki/osrs/"
	}
	if cfg.LLM.Timeout == 0 {
		cfg.LLM.Timeout = 30
	}
	if cfg.LLM.BaseURL == "" {
		cfg.LLM.BaseURL = "https://openrouter.ai/api/v1"
	}

	return &cfg, nil
}

// expandEnv expands ${VAR} and ${VAR:-default} placeholders.
func expandEnv(s string) string {
	return os.Expand(s, func(key string) string {
		if val, ok := os.LookupEnv(key); ok {
			return val
		}
		// Check for ${VAR:-default} syntax
		if idx := strings.Index(key, ":-"); idx > 0 {
			varName := key[:idx]
			defaultVal := key[idx+2:]
			if val, ok := os.LookupEnv(varName); ok {
				return val
			}
			return defaultVal
		}
		return ""
	})
}
