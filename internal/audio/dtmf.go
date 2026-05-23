package audio

import "encoding/binary"

// RFC 2833 / RFC 4733 DTMF payload type (standard default).
const DTMFPayloadType = 101

// DTMFEvent is a decoded RFC 2833/4733 telephone-event payload.
type DTMFEvent struct {
	Digit    byte   // '0'–'9', '*', or '#'
	End      bool   // true when the E bit is set (key released)
	Duration uint16 // in RTP timestamp units (8 kHz)
}

// DecodeDTMF decodes a 4-byte RFC 2833 payload.
// Returns false if the payload is shorter than 4 bytes or the event code
// maps to something other than digits, *, or #.
func DecodeDTMF(payload []byte) (DTMFEvent, bool) {
	if len(payload) < 4 {
		return DTMFEvent{}, false
	}
	event := payload[0]
	end := payload[1]&0x80 != 0
	duration := binary.BigEndian.Uint16(payload[2:4])

	digit, ok := dtmfEventToDigit(event)
	if !ok {
		return DTMFEvent{}, false
	}
	return DTMFEvent{Digit: digit, End: end, Duration: duration}, true
}

// dtmfEventToDigit converts an RFC 2833 event code (0–11) to the corresponding
// ASCII character. Codes 0–9 map to '0'–'9'; 10 = '*'; 11 = '#'.
func dtmfEventToDigit(event byte) (byte, bool) {
	switch {
	case event <= 9:
		return '0' + event, true
	case event == 10:
		return '*', true
	case event == 11:
		return '#', true
	default:
		return 0, false
	}
}
