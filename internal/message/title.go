package message

import "strings"

// Title turns a box message code such as PROBE1/TEMP/OVER/9.5 into the text the
// user reads. It follows the iOS app (Models/NotiMessage.swift), so a push and the
// in-app list say the same thing, except for SENSOR. Unknown codes are returned unchanged.
func Title(raw string) string {
	p := strings.Split(raw, "/")
	at := func(i int) string {
		if i < len(p) {
			return p[i]
		}
		return ""
	}
	pick := func(cond bool, yes, no string) string {
		if cond {
			return yes
		}
		return no
	}
	temperature := func(state string) string {
		switch state {
		case "OVER":
			return "อุณหภูมิสูงเกินเกณฑ์"
		case "LOWER":
			return "อุณหภูมิต่ำกว่าเกณฑ์"
		}
		return "อุณหภูมิกลับเข้าช่วงปกติ"
	}

	switch at(0) {
	case "TEMP":
		return temperature(at(1))
	case "SD":
		return pick(at(1) == "ON", "SD card ปกติ", "SD card มีปัญหา")
	case "AC":
		return pick(at(1) == "ON", "ไฟกลับมาแล้ว", "ไฟดับ")
	case "INTERNET":
		return pick(at(1) == "ON", "อินเทอร์เน็ตกลับมาแล้ว", "อินเทอร์เน็ตหลุด")
	case "REPORT":
		return "รายงาน: " + strings.Join(p[1:], " ")
	}

	if !strings.HasPrefix(at(0), "PROBE") {
		return raw
	}
	probe := strings.ReplaceAll(at(0), "PROBE", "Probe ")
	on := at(2) == "ON"
	switch {
	case at(1) == "TEMP":
		return probe + ": " + temperature(at(2))
	case at(1) == "SENSOR":
		// The legacy log service reads SENSOR/ON as disconnected, the iOS app as
		// recovered. Stay neutral until the box's meaning is confirmed.
		return probe + ": สถานะเซนเซอร์เปลี่ยน"
	case strings.HasPrefix(at(1), "DOOR"):
		door := strings.ReplaceAll(at(1), "DOOR", "ประตู ")
		return probe + ": " + door + " " + pick(on, "เปิด", "ปิด")
	}
	return raw
}
