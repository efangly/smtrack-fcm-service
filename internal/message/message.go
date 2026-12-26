// Package message decodes what the backend publishes on the FCM queue.
package message

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Pattern is the NestJS message pattern the backend publishes (FCM_PUSH_PATTERN).
const Pattern = "fcm-push"

// Characters FCM accepts in a topic name.
var topicChars = regexp.MustCompile(`^[a-zA-Z0-9\-_.~%]+$`)

// Push is one notification for one box.
type Push struct {
	Serial     string `json:"serial"`
	DeviceName string `json:"deviceName"`
	// Where the box is installed. Empty for a box that is not installed.
	TenantID     string `json:"tenantId"`
	DepartmentID string `json:"departmentId"`
	Notification struct {
		Title string `json:"title"`
		Body  string `json:"body"`
	} `json:"notification"`
	Data map[string]string `json:"data"`
}

// Topics lists who may see this alert, following the backend's access scope.
// Door alerts have their own topics so a user can switch them off. The service
// role does not get the development tenant's alerts. TMS boxes have their own
// topics too ("-tms"), before any "-door", for the same reason.
func (p Push) Topics(devTenant string) []string {
	topics := []string{"scope_all"}
	if devTenant == "" || p.TenantID != devTenant {
		topics = append(topics, "scope_service")
	}
	if p.TenantID != "" && topicChars.MatchString(p.TenantID) {
		topics = append(topics, "tenant_"+p.TenantID)
		if p.DepartmentID != "" && topicChars.MatchString(p.DepartmentID) {
			topics = append(topics, "dept_"+p.DepartmentID)
		}
	}
	suffix := ""
	if p.isTMS() {
		suffix = "-tms"
	}
	if p.isDoor() {
		suffix += "-door"
	}
	for i := range topics {
		topics[i] += suffix
	}
	return topics
}

// Condition addresses all the topics in one send, so a phone on several of them
// gets one push. FCM allows up to five topics here; Topics returns at most four.
func (p Push) Condition(devTenant string) string {
	topics := p.Topics(devTenant)
	for i, topic := range topics {
		topics[i] = "'" + topic + "' in topics"
	}
	return strings.Join(topics, " || ")
}

func (p Push) isTMS() bool { return p.Data["product"] == "legacy" }

// A TMS box (data.product "legacy") sends a sentence such as
// "Bacteria Door is close. (...)" instead of a code. The match is case-sensitive:
// a box can be named "... door" and still send temperature alerts.
func (p Push) isDoor() bool {
	code := p.Notification.Title
	if p.isTMS() {
		return strings.Contains(code, "Door is ")
	}
	for _, part := range strings.Split(code, "/") {
		if strings.HasPrefix(part, "DOOR") {
			return true
		}
	}
	return false
}

// Headline is the box's name, as the legacy system used, or its serial.
func (p Push) Headline() string {
	if p.DeviceName != "" {
		return p.DeviceName
	}
	return p.Serial
}

// Text is what happened: the translated code with its reading, or the backend's
// detail for a code this service does not know.
func (p Push) Text() string {
	code := p.Notification.Title
	text := Title(code)
	if text == code {
		if p.Notification.Body != "" {
			return p.Notification.Body
		}
		return text
	}
	parts := strings.Split(code, "/")
	if len(parts) == 4 && parts[1] == "TEMP" && (parts[2] == "OVER" || parts[2] == "LOWER") {
		text += " (" + parts[3] + "°C)"
	}
	return text
}

// Decode reads a NestJS RMQ envelope: {"pattern": "...", "data": {...}}.
// An error means the message can never be sent.
func Decode(body []byte) (Push, error) {
	var envelope struct {
		Pattern string `json:"pattern"`
		Data    Push   `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return Push{}, fmt.Errorf("invalid JSON: %w", err)
	}
	p := envelope.Data
	switch {
	case envelope.Pattern != Pattern:
		return p, fmt.Errorf("unknown pattern %q", envelope.Pattern)
	case p.Serial == "":
		return p, errors.New("serial is empty")
	case p.Notification.Title == "":
		return p, errors.New("notification.title is empty")
	}
	return p, nil
}
