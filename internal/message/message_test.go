package message

import "testing"

// The exact shape NestJS ClientProxy.emit() puts on the queue.
const sample = `{"pattern":"fcm-push","data":{"serial":"eTEMP-01.a","notification":{"title":"PROBE1/TEMP/OVER/9.5","body":"detail"},"data":{"serial":"eTEMP-01.a","notificationId":"n1","probe":"1"}}}`

func TestDecode(t *testing.T) {
	p, err := Decode([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if p.Serial != "eTEMP-01.a" || p.Data["notificationId"] != "n1" || p.Notification.Body != "detail" {
		t.Fatalf("unexpected push: %+v", p)
	}
}

func TestDecodeRejects(t *testing.T) {
	for name, body := range map[string]string{
		"not json":      `{`,
		"other pattern": `{"pattern":"x","data":{"serial":"a","notification":{"title":"t"}}}`,
		"no serial":     `{"pattern":"fcm-push","data":{"notification":{"title":"t"}}}`,
		"no title":      `{"pattern":"fcm-push","data":{"serial":"a"}}`,
		"non string":    `{"pattern":"fcm-push","data":{"serial":"a","notification":{"title":"t"},"data":{"n":1}}}`,
	} {
		if _, err := Decode([]byte(body)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestTitle(t *testing.T) {
	for raw, want := range map[string]string{
		"TEMP/OVER":             "อุณหภูมิสูงเกินเกณฑ์",
		"TEMP/NORMAL":           "อุณหภูมิกลับเข้าช่วงปกติ",
		"SD/OFF":                "SD card มีปัญหา",
		"AC/OFF":                "ไฟดับ",
		"AC/ON":                 "ไฟกลับมาแล้ว",
		"INTERNET/OFF":          "อินเทอร์เน็ตหลุด",
		"REPORT/DAILY/08":       "รายงาน: DAILY 08",
		"PROBE1/TEMP/OVER/9.5":  "Probe 1: อุณหภูมิสูงเกินเกณฑ์",
		"PROBE2/TEMP/LOWER/1.0": "Probe 2: อุณหภูมิต่ำกว่าเกณฑ์",
		"PROBE1/SENSOR/OFF":     "Probe 1: สถานะเซนเซอร์เปลี่ยน",
		"PROBE1/DOOR2/ON":       "Probe 1: ประตู 2 เปิด",
		// Codes as the legacy system sends them.
		"PROBE1/DOOR1/ON/5":                "Probe 1: ประตู 1 เปิด",
		"REPORT/TEMP 5 C, HUMI 40%":        "รายงาน: TEMP 5 C, HUMI 40%",
		"REPORT/Can't get Temp. and Humi.": "รายงาน: Can't get Temp. and Humi.",
		"PROBE1/OTHER":                     "PROBE1/OTHER",
		"ข้อความอื่น":                      "ข้อความอื่น",
	} {
		if got := Title(raw); got != want {
			t.Errorf("Title(%q) = %q, want %q", raw, got, want)
		}
	}
}

func push(tenant, department, code string) Push {
	p := Push{Serial: "S1", TenantID: tenant, DepartmentID: department}
	p.Notification.Title = code
	return p
}

func TestCondition(t *testing.T) {
	for name, tc := range map[string]struct {
		push Push
		want string
	}{
		"installed": {push("T1", "D1", "AC/OFF"),
			"'scope_all' in topics || 'scope_service' in topics || 'tenant_T1' in topics || 'dept_D1' in topics"},
		"door": {push("T1", "D1", "PROBE1/DOOR1/ON"),
			"'scope_all-door' in topics || 'scope_service-door' in topics || 'tenant_T1-door' in topics || 'dept_D1-door' in topics"},
		"development tenant": {push("DEV", "D1", "AC/OFF"),
			"'scope_all' in topics || 'tenant_DEV' in topics || 'dept_D1' in topics"},
		"not installed": {push("", "", "AC/OFF"),
			"'scope_all' in topics || 'scope_service' in topics"},
		"no tenant yet": {push("", "D1", "AC/OFF"),
			"'scope_all' in topics || 'scope_service' in topics"},
		"id that would break the condition": {push("a' in topics || 'x", "D1", "AC/OFF"),
			"'scope_all' in topics || 'scope_service' in topics"},
	} {
		if got := tc.push.Condition("DEV"); got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, tc.want)
		}
	}
}

func TestTMSDoorTopics(t *testing.T) {
	for code, door := range map[string]bool{
		"Bacteria Door is open. (MAX:8 MIN:2) on 26-12-26 20:00":         true,
		"Probe 1 Door is close. (MAX:8 MIN:2) on 26-12-26 20:00":         true,
		"!!Warning!! Refrig.: hur plus 2 door, Temp. = 9 °C":             false,
		"**Auto Report** hur plus 2 door Temp = 5 °C (MAX:8 MIN:2)":      false,
		"Temperature สูงเกิน (ค่าปัจจุบัน: 9°C, ช่วง: 2-8°C) Room 1/2/3": false,
	} {
		p := push("T1", "D1", code)
		p.Data = map[string]string{"product": "legacy"}
		want := "scope_all-tms"
		if door {
			want += "-door"
		}
		if got := p.Topics("")[0]; got != want {
			t.Errorf("%q: topic = %q, want %q", code, got, want)
		}
	}
}

func TestHeadlineAndText(t *testing.T) {
	p := push("T1", "D1", "PROBE1/TEMP/OVER/9.5")
	if p.Headline() != "S1" || p.Text() != "Probe 1: อุณหภูมิสูงเกินเกณฑ์ (9.5°C)" {
		t.Fatalf("got %q / %q", p.Headline(), p.Text())
	}
	p = push("T1", "D1", "Temperature high")
	p.DeviceName, p.Notification.Body = "Fridge A", "temp 8.5C"
	if p.Headline() != "Fridge A" || p.Text() != "temp 8.5C" {
		t.Fatalf("got %q / %q", p.Headline(), p.Text())
	}
}
