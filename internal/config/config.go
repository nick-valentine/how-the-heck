package config

import (
	"os"
	"path/filepath"
)

// Config holds all configuration parameters for the How the Heck CLI tool.
type Config struct {
	DBPath   string // Path to the local sqlite/metadata database.
	Provider string // LLM provider (e.g., openai, anthropic, local).
	APIKey   string // Authentication key for the AI provider.
	APIBase  string // Custom API base URL for local or alternative OpenAI-compatible endpoints.
	Model    string // Target model name (e.g., gpt-4o, claude-3-5-sonnet).
	LogLevel string // Logging level (debug, info, warn, error).
}

// Load loads application configuration from environment variables with sensible fallbacks.
func Load() (*Config, error) {
	homeDir, err := os.UserHomeDir()
	var defaultDB string
	if err == nil {
		defaultDB = filepath.Join(homeDir, ".hth", "hth.db")
	} else {
		defaultDB = "hth.db"
	}

	apiKey := getEnv("OPENAI_API_KEY", "")
	if apiKey == "" {
		apiKey = getEnv("ANTHROPIC_API_KEY", "")
	}

	cfg := &Config{
		DBPath:   getEnv("HTH_DB_PATH", defaultDB),
		Provider: getEnv("HTH_PROVIDER", "openai"),
		APIKey:   apiKey,
		APIBase:  getEnv("OPENAI_API_BASE", "https://api.openai.com/v1"),
		Model:    getEnv("HTH_MODEL", "gpt-4o"),
		LogLevel: getEnv("HTH_LOG_LEVEL", "info"),
	}

	return cfg, nil
}

// getEnv retrieves an environment variable or returns a fallback value.
func getEnv(key, defaultValue string) string {
	if val, ok := os.LookupEnv(key); ok {
		return val
	}
	return defaultValue
}
