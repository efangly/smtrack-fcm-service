package consumer

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

type Consumer struct {
	URL             string
	Queue           string
	DeadLetterQueue string
	Handler         *Handler
	Log             *slog.Logger

	ready atomic.Bool
}

// Ready reports whether the service is consuming.
func (c *Consumer) Ready() bool { return c.ready.Load() }

// Run consumes until ctx is cancelled, reconnecting with backoff.
func (c *Consumer) Run(ctx context.Context) {
	delay := time.Second
	for ctx.Err() == nil {
		started := time.Now()
		err := c.session(ctx)
		c.ready.Store(false)
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) > time.Minute {
			delay = time.Second
		}
		c.Log.Error("broker session ended, reconnecting", "error", err.Error(), "in", delay.String())
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(delay*2, 30*time.Second)
	}
}

// session is one connection's lifetime.
func (c *Consumer) session(ctx context.Context) error {
	if _, err := amqp.ParseURI(c.URL); err != nil {
		// The parse error can quote the URL, which holds the password.
		return errors.New("RABBITMQ_URL is not a valid AMQP URL")
	}
	conn, err := amqp.Dial(c.URL)
	if err != nil {
		return err
	}
	defer conn.Close()
	ch, err := conn.Channel()
	if err != nil {
		return err
	}

	// The backend declares the same queue as durable with no arguments. Adding any
	// argument here makes the broker refuse one of the two with PRECONDITION_FAILED.
	for _, name := range []string{c.Queue, c.DeadLetterQueue} {
		if _, err := ch.QueueDeclare(name, true, false, false, false, nil); err != nil {
			return err
		}
	}
	if err := ch.Qos(1, 0, false); err != nil {
		return err
	}
	if err := ch.Confirm(false); err != nil {
		return err
	}
	deliveries, err := ch.Consume(c.Queue, "", false, false, false, false, nil)
	if err != nil {
		return err
	}
	c.ready.Store(true)
	c.Log.Info("consuming", "queue", c.Queue)

	// Cancelled when the connection is lost or the service stops, so that the worker
	// stops retrying. Unacked messages go back to the queue when the channel closes.
	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	closed := conn.NotifyClose(make(chan *amqp.Error, 1))
	channelClosed := ch.NotifyClose(make(chan *amqp.Error, 1))

	// One message at a time, settled before the broker sends the next, so pushes
	// leave in queue order. The goroutine lets a lost connection stop its retries.
	var worker sync.WaitGroup
	worker.Add(1)
	go func() {
		defer worker.Done()
		for {
			select {
			case <-sessionCtx.Done():
				return
			case d, ok := <-deliveries:
				if !ok {
					cancel()
					return
				}
				if sessionCtx.Err() != nil {
					return
				}
				c.settle(ch, d, c.Handler.Handle(sessionCtx, d.Body))
			}
		}
	}()

	select {
	case <-sessionCtx.Done():
		err = errors.New("consumer stopped")
	case e := <-closed:
		err = closeError(e)
	case e := <-channelClosed:
		err = closeError(e)
	}
	cancel()
	worker.Wait()
	return err
}

func closeError(e *amqp.Error) error {
	if e == nil {
		return errors.New("connection closed")
	}
	return e
}

func (c *Consumer) settle(ch *amqp.Channel, d amqp.Delivery, outcome Outcome) {
	var err error
	switch outcome {
	case Ack:
		err = d.Ack(false)
	case Requeue:
		err = d.Nack(false, true)
	case DeadLetter:
		if publishErr := c.deadLetter(ch, d); publishErr != nil {
			c.Log.Error("dead letter publish failed, requeued", "error", publishErr.Error())
			time.Sleep(time.Second)
			err = d.Nack(false, true)
		} else {
			err = d.Ack(false)
		}
	}
	if err != nil {
		c.Log.Warn("could not settle delivery", "error", err.Error())
	}
}

// deadLetter copies the message and waits for the broker to confirm it, so the
// original is only acked once the copy is stored.
func (c *Consumer) deadLetter(ch *amqp.Channel, d amqp.Delivery) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	confirm, err := ch.PublishWithDeferredConfirmWithContext(ctx, "", c.DeadLetterQueue, false, false, amqp.Publishing{
		DeliveryMode: amqp.Persistent,
		ContentType:  d.ContentType,
		Timestamp:    time.Now(),
		Body:         d.Body,
	})
	if err != nil {
		return err
	}
	ok, err := confirm.WaitContext(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("broker rejected the message")
	}
	return nil
}
