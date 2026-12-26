//go:build e2e

// Runs against a real broker: RABBITMQ_TEST_URL=amqp://... go test -tags e2e ./...
// It uses its own uniquely named queues and deletes them afterwards.
package consumer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/efangly/smtrack-fcm-service/internal/message"
)

type chanSender chan message.Push

func (s chanSender) Send(_ context.Context, p message.Push) error { s <- p; return nil }

func TestConsumerAgainstBroker(t *testing.T) {
	url := os.Getenv("RABBITMQ_TEST_URL")
	if url == "" {
		t.Skip("RABBITMQ_TEST_URL is not set")
	}
	queue := fmt.Sprintf("fcm_notification_queue_e2e_%d", time.Now().UnixNano())

	conn, err := amqp.Dial(url)
	if err != nil {
		t.Fatal("cannot connect to the test broker")
	}
	defer conn.Close()
	ch, err := conn.Channel()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, name := range []string{queue, queue + "_dlq"} {
			if _, err := ch.QueueDelete(name, false, false, false); err != nil {
				t.Errorf("delete %s: %v", name, err)
			}
		}
	}()

	sent := make(chanSender, 10)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	c := &Consumer{URL: url, Queue: queue, DeadLetterQueue: queue + "_dlq", Handler: NewHandler(sent, log), Log: log}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); c.Run(ctx) }()
	defer func() { cancel(); <-done }()
	waitFor(t, c.Ready)

	for _, body := range []string{`not json`, valid} {
		if err := ch.Publish("", queue, false, false, amqp.Publishing{Body: []byte(body)}); err != nil {
			t.Fatal(err)
		}
	}

	select {
	case p := <-sent:
		if p.Serial != "S1" {
			t.Fatalf("sent %+v", p)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("valid message was not sent")
	}
	waitFor(t, func() bool {
		d, ok, err := ch.Get(queue+"_dlq", true)
		return err == nil && ok && string(d.Body) == "not json"
	})
	waitFor(t, func() bool {
		q, err := ch.QueueDeclarePassive(queue, true, false, false, false, nil)
		return err == nil && q.Messages == 0
	})
}

// flakySender fails the first attempt, so that message has to be retried.
type flakySender struct {
	failed bool
	sent   chan string
}

func (s *flakySender) Send(_ context.Context, p message.Push) error {
	if !s.failed {
		s.failed = true
		return errors.New("unavailable")
	}
	s.sent <- p.Data["notificationId"]
	return nil
}

func TestConsumerSendsInQueueOrder(t *testing.T) {
	url := os.Getenv("RABBITMQ_TEST_URL")
	if url == "" {
		t.Skip("RABBITMQ_TEST_URL is not set")
	}
	queue := fmt.Sprintf("fcm_notification_queue_e2e_%d", time.Now().UnixNano())

	conn, err := amqp.Dial(url)
	if err != nil {
		t.Fatal("cannot connect to the test broker")
	}
	defer conn.Close()
	ch, err := conn.Channel()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, name := range []string{queue, queue + "_dlq"} {
			if _, err := ch.QueueDelete(name, false, false, false); err != nil {
				t.Errorf("delete %s: %v", name, err)
			}
		}
	}()
	if _, err := ch.QueueDeclare(queue, true, false, false, false, nil); err != nil {
		t.Fatal(err)
	}

	// Published before the consumer starts, so all of them are waiting at once.
	const count = 5
	for i := range count {
		body := strings.Replace(valid, `"n1"`, fmt.Sprintf(`"n%d"`, i), 1)
		if err := ch.Publish("", queue, false, false, amqp.Publishing{Body: []byte(body)}); err != nil {
			t.Fatal(err)
		}
	}

	sender := &flakySender{sent: make(chan string, count)}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	c := &Consumer{URL: url, Queue: queue, DeadLetterQueue: queue + "_dlq", Handler: NewHandler(sender, log), Log: log}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); c.Run(ctx) }()
	defer func() { cancel(); <-done }()

	for i := range count {
		select {
		case id := <-sender.sent:
			if want := fmt.Sprintf("n%d", i); id != want {
				t.Fatalf("sent %s, want %s", id, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("message %d was not sent", i)
		}
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("timed out")
}
