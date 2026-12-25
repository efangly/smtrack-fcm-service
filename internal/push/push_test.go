package push

import (
	"testing"

	"github.com/efangly/smtrack-fcm-service/internal/message"
)

func TestBuild(t *testing.T) {
	p := message.Push{Serial: "S1", Data: map[string]string{"serial": "S1", "notificationId": "n1"}}
	p.Notification.Title = "AC/OFF"
	p.Notification.Body = "detail"

	m := Build(p, "")
	if m.Condition == "" || m.Topic != "" || m.Notification.Title != "S1" || m.Notification.Body != "ไฟดับ" {
		t.Fatalf("unexpected message: %+v", m)
	}
	if m.Data["notificationId"] != "n1" || m.APNS.Payload.Aps.Sound != "default" || m.Android.Notification.ChannelID != "alerts" {
		t.Fatalf("unexpected platform settings: %+v", m)
	}
}
