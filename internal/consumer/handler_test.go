package consumer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/efangly/smtrack-fcm-service/internal/message"
	"github.com/efangly/smtrack-fcm-service/internal/push"
)

const valid = `{"pattern":"fcm-push","data":{"serial":"S1","notification":{"title":"AC/OFF","body":""},"data":{"notificationId":"n1"}}}`

type fakeSender struct {
	errs  []error // returned in order, then nil
	calls int
}

func (f *fakeSender) Send(context.Context, message.Push) error {
	f.calls++
	if f.calls <= len(f.errs) {
		return f.errs[f.calls-1]
	}
	return nil
}

func testHandler(s Sender) *Handler {
	h := NewHandler(s, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h.backoff = []time.Duration{time.Millisecond, time.Millisecond}
	return h
}

func TestHandle(t *testing.T) {
	temporary := errors.New("unavailable")
	permanent := fmt.Errorf("%w: bad", push.ErrPermanent)

	for name, tc := range map[string]struct {
		body  string
		errs  []error
		want  Outcome
		calls int
	}{
		"sent":            {valid, nil, Ack, 1},
		"invalid":         {`{`, nil, DeadLetter, 0},
		"permanent":       {valid, []error{permanent}, DeadLetter, 1},
		"passes on retry": {valid, []error{temporary, temporary}, Ack, 3},
		"retries used up": {valid, []error{temporary, temporary, temporary}, DeadLetter, 3},
	} {
		s := &fakeSender{errs: tc.errs}
		if got := testHandler(s).Handle(context.Background(), []byte(tc.body)); got != tc.want || s.calls != tc.calls {
			t.Errorf("%s: outcome %d after %d calls, want %d after %d", name, got, s.calls, tc.want, tc.calls)
		}
	}
}

func TestHandleSkipsRedeliveryOfASentPush(t *testing.T) {
	s := &fakeSender{}
	h := testHandler(s)
	for range 2 {
		if got := h.Handle(context.Background(), []byte(valid)); got != Ack {
			t.Fatalf("outcome %d", got)
		}
	}
	if s.calls != 1 {
		t.Fatalf("sent %d times", s.calls)
	}
}

func TestHandleRequeuesOnShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	h := testHandler(&fakeSender{errs: []error{errors.New("unavailable")}})
	h.backoff = []time.Duration{time.Hour}
	time.AfterFunc(20*time.Millisecond, cancel)

	if got := h.Handle(ctx, []byte(valid)); got != Requeue {
		t.Fatalf("outcome %d, want requeue", got)
	}
}

func TestRecentForgetsTheOldest(t *testing.T) {
	r := newRecent(2)
	r.add("a")
	r.add("b")
	r.add("c")
	if r.has("a") || !r.has("b") || !r.has("c") {
		t.Fatal("expected only the two newest ids")
	}
}
