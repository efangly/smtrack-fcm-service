// Package config reads the service settings from the environment.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
)

type Config struct {
	RabbitMQURL     string
	Queue           string
	DeadLetterQueue string
	Prefetch        int
	ProjectID       string
	CredentialsFile string
	DevTenantID     string
	HealthAddr      string
}

// Load validates the environment. It never puts a setting's value in an error,
// because the broker URL and the key file hold credentials.
func Load() (Config, error) {
	c := Config{
		RabbitMQURL:     os.Getenv("RABBITMQ_URL"),
		Queue:           env("RABBITMQ_FCM_QUEUE", "fcm_notification_queue"),
		ProjectID:       env("FIREBASE_PROJECT_ID", "thanes-app"),
		CredentialsFile: os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"),
		HealthAddr:      env("HEALTH_ADDR", ":8080"),
		DevTenantID:     os.Getenv("DEV_TENANT_ID"),
	}
	c.DeadLetterQueue = c.Queue + "_dlq"

	prefetch, err := strconv.Atoi(env("PREFETCH", "10"))
	if err != nil || prefetch < 1 {
		return c, errors.New("PREFETCH must be a positive integer")
	}
	c.Prefetch = prefetch

	if c.RabbitMQURL == "" {
		return c, errors.New("RABBITMQ_URL is required")
	}
	if c.CredentialsFile == "" {
		return c, errors.New("GOOGLE_APPLICATION_CREDENTIALS is required")
	}
	return c, checkProject(c.CredentialsFile, c.ProjectID)
}

// checkProject stops a key of another Firebase project from being used: FCM would
// accept every message and no app would receive it.
func checkProject(path, want string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read service account key: %w", err)
	}
	var key struct {
		ProjectID string `json:"project_id"`
	}
	if json.Unmarshal(raw, &key) != nil {
		return errors.New("service account key is not valid JSON")
	}
	if key.ProjectID != want {
		return fmt.Errorf("service account key belongs to project %q, expected %q", key.ProjectID, want)
	}
	return nil
}

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}
