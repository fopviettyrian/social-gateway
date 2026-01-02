package config

import "os"

// Config holds all configuration for the gateway service
type Config struct {
	Port            string
	ServiceAURL     string
	ServiceBURL     string
	AllowedOrigins  string
}

// LoadConfig loads configuration from environment variables with defaults
func LoadConfig() *Config {
	return &Config{
		Port:            getEnv("PORT", "8888"),
		ServiceAURL:     getEnv("SERVICE_A_URL", "http://localhost:8080"),
		ServiceBURL:     getEnv("SERVICE_B_URL", "http://localhost:8081"),
		AllowedOrigins:  getEnv("CORS_ORIGINS", "http://localhost:5173"),
	}
}

// getEnv gets an environment variable or returns a default value
func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
