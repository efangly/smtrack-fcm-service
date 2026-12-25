package config

import (
	"os"
	"path/filepath"
	"testing"
)

func keyFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "key.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoad(t *testing.T) {
	t.Setenv("RABBITMQ_URL", "amqp://localhost")
	t.Setenv("RABBITMQ_FCM_QUEUE", "")
	t.Setenv("FIREBASE_PROJECT_ID", "")
	t.Setenv("PREFETCH", "")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", keyFile(t, `{"project_id":"thanes-app"}`))

	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Queue != "fcm_notification_queue" || c.DeadLetterQueue != "fcm_notification_queue_dlq" || c.Prefetch != 10 {
		t.Fatalf("unexpected defaults: %+v", c)
	}
}

func TestLoadRejectsKeyOfAnotherProject(t *testing.T) {
	t.Setenv("RABBITMQ_URL", "amqp://localhost")
	t.Setenv("FIREBASE_PROJECT_ID", "")
	t.Setenv("PREFETCH", "")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", keyFile(t, `{"project_id":"smtemp-f7de5"}`))

	if _, err := Load(); err == nil {
		t.Fatal("expected a project mismatch error")
	}
}
