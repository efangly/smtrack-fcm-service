// Package consumer reads the FCM queue and decides what happens to each message.
package consumer

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/efangly/smtrack-fcm-service/internal/message"
	"github.com/efangly/smtrack-fcm-service/internal/push"
)

type Sender interface {
	Send(context.Context, message.Push) error
}

// Outcome is what to do with a delivery.
type Outcome int

const (
	Ack        Outcome = iota // sent, or already sent
	DeadLetter                // cannot be sent: keep it for a person to look at
	Requeue                   // shutting down: leave it for the next run
)

// Handler sends one message, retrying failures that may pass.
type Handler struct {
	sender  Sender
	log     *slog.Logger
	backoff []time.Duration // one entry per retry
	timeout time.Duration   // per attempt
	sent    *recent
}

func NewHandler(sender Sender, log *slog.Logger) *Handler {
	return &Handler{
		sender:  sender,
		log:     log,
		backoff: []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second},
		timeout: 10 * time.Second,
		sent:    newRecent(10_000),
	}
}

func (h *Handler) Handle(ctx context.Context, body []byte) Outcome {
	p, err := message.Decode(body)
	if err != nil {
		h.log.Error("invalid message", "error", err.Error())
		return DeadLetter
	}
	id := p.Data["notificationId"]
	log := h.log.With("serial", p.Serial, "notificationId", id)
	if id != "" && h.sent.has(id) {
		log.Info("already sent, skipped")
		return Ack
	}

	for attempt := 0; ; attempt++ {
		if ctx.Err() != nil {
			return Requeue
		}
		sendCtx, cancel := context.WithTimeout(ctx, h.timeout)
		err = h.sender.Send(sendCtx, p)
		cancel()

		switch {
		case err == nil:
			if id != "" {
				h.sent.add(id)
			}
			log.Info("push sent", "tenantId", p.TenantID, "departmentId", p.DepartmentID)
			return Ack
		case ctx.Err() != nil:
			return Requeue
		case errors.Is(err, push.ErrPermanent) || attempt >= len(h.backoff):
			log.Error("push failed", "attempts", attempt+1, "error", err.Error())
			return DeadLetter
		}

		log.Warn("push failed, retrying", "attempt", attempt+1, "error", err.Error())
		select {
		case <-ctx.Done():
			return Requeue
		case <-time.After(h.backoff[attempt]):
		}
	}
}

// recent remembers the last sent notification ids, in this process only.
type recent struct {
	mu    sync.Mutex
	seen  map[string]struct{}
	order []string
	next  int
}

func newRecent(size int) *recent {
	return &recent{seen: make(map[string]struct{}, size), order: make([]string, size)}
}

func (r *recent) has(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.seen[id]
	return ok
}

func (r *recent) add(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.seen[id]; ok {
		return
	}
	delete(r.seen, r.order[r.next])
	r.order[r.next] = id
	r.seen[id] = struct{}{}
	r.next = (r.next + 1) % len(r.order)
}
