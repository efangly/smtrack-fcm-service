// Package push sends notifications through Firebase Cloud Messaging.
package push

import (
	"context"
	"errors"
	"fmt"

	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/messaging"

	"github.com/efangly/smtrack-fcm-service/internal/message"
)

// ErrPermanent marks a send that would fail the same way every time.
var ErrPermanent = errors.New("permanent send failure")

type FCM struct {
	client    *messaging.Client
	devTenant string
}

// NewFCM uses the key file named by GOOGLE_APPLICATION_CREDENTIALS.
func NewFCM(ctx context.Context, projectID, devTenant string) (*FCM, error) {
	app, err := firebase.NewApp(ctx, &firebase.Config{ProjectID: projectID})
	if err != nil {
		return nil, err
	}
	client, err := app.Messaging(ctx)
	if err != nil {
		return nil, err
	}
	return &FCM{client: client, devTenant: devTenant}, nil
}

func (f *FCM) Send(ctx context.Context, p message.Push) error {
	_, err := f.client.Send(ctx, Build(p, f.devTenant))
	if err == nil {
		return nil
	}
	if messaging.IsInvalidArgument(err) || messaging.IsSenderIDMismatch(err) ||
		messaging.IsThirdPartyAuthError(err) || messaging.IsUnregistered(err) {
		return fmt.Errorf("%w: %v", ErrPermanent, err)
	}
	return err
}

// Build is the FCM message for one push. Android channel and icon must match the app.
func Build(p message.Push, devTenant string) *messaging.Message {
	return &messaging.Message{
		Condition: p.Condition(devTenant),
		Notification: &messaging.Notification{
			Title: p.Headline(),
			Body:  p.Text(),
		},
		Data: p.Data,
		Android: &messaging.AndroidConfig{
			Priority: "high",
			Notification: &messaging.AndroidNotification{
				ChannelID: "alerts",
				Icon:      "ic_stat_sm",
				Sound:     "default",
			},
		},
		APNS: &messaging.APNSConfig{
			Headers: map[string]string{"apns-priority": "10"},
			Payload: &messaging.APNSPayload{Aps: &messaging.Aps{Sound: "default"}},
		},
	}
}
