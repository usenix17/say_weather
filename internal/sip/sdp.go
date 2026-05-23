package sip

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// SDPOffer contains the fields we extract from the remote INVITE SDP.
type SDPOffer struct {
	RemoteIP         string
	RemotePort       int
	Codecs           []int // RTP payload types, in preference order
	TelephoneEventPT int   // RFC 2833 payload type from a=rtpmap; -1 if absent
}

// ParseOffer extracts audio connection info from an SDP offer body.
func ParseOffer(body []byte) (*SDPOffer, error) {
	offer := &SDPOffer{TelephoneEventPT: -1}
	sessionIP := ""

	for _, rawLine := range strings.Split(string(body), "\n") {
		line := strings.TrimRight(rawLine, "\r")
		switch {
		case strings.HasPrefix(line, "c=IN IP4 "):
			sessionIP = strings.TrimPrefix(line, "c=IN IP4 ")
			if offer.RemoteIP == "" {
				offer.RemoteIP = sessionIP
			}

		case strings.HasPrefix(line, "m=audio "):
			fields := strings.Fields(line)
			if len(fields) < 4 {
				return nil, errors.New("sdp: malformed m=audio line")
			}
			port, err := strconv.Atoi(fields[1])
			if err != nil || port <= 0 {
				return nil, fmt.Errorf("sdp: bad port %q", fields[1])
			}
			offer.RemotePort = port
			offer.Codecs = offer.Codecs[:0]
			for _, s := range fields[3:] {
				pt, err := strconv.Atoi(s)
				if err == nil {
					offer.Codecs = append(offer.Codecs, pt)
				}
			}
			offer.RemoteIP = sessionIP

		case strings.HasPrefix(line, "a=rtpmap:"):
			// a=rtpmap:<pt> telephone-event/8000
			rest := strings.TrimPrefix(line, "a=rtpmap:")
			parts := strings.SplitN(rest, " ", 2)
			if len(parts) == 2 && strings.HasPrefix(strings.ToLower(parts[1]), "telephone-event") {
				if pt, err := strconv.Atoi(parts[0]); err == nil {
					offer.TelephoneEventPT = pt
				}
			}
		}
	}

	if offer.RemoteIP == "" {
		return nil, errors.New("sdp: no connection address found")
	}
	if offer.RemotePort == 0 {
		return nil, errors.New("sdp: no audio port found")
	}
	return offer, nil
}

// ChooseCodec picks PCMU (0) if offered, then PCMA (8), else returns -1.
func ChooseCodec(offered []int) int {
	for _, pt := range offered {
		if pt == 0 || pt == 8 {
			return pt
		}
	}
	return -1
}

// BuildAnswer returns an SDP answer that accepts the given audio payload type
// and advertises RFC 2833 telephone-event on PT 101.
func BuildAnswer(localIP string, localPort, payloadType int) []byte {
	codecName := "PCMU"
	if payloadType == 8 {
		codecName = "PCMA"
	}
	origin := strconv.FormatInt(time.Now().UnixNano()/1e6, 10)
	return []byte(fmt.Sprintf(
		"v=0\r\n"+
			"o=- %s 1 IN IP4 %s\r\n"+
			"s=-\r\n"+
			"c=IN IP4 %s\r\n"+
			"t=0 0\r\n"+
			"m=audio %d RTP/AVP %d 101\r\n"+
			"a=rtpmap:%d %s/8000\r\n"+
			"a=rtpmap:101 telephone-event/8000\r\n"+
			"a=fmtp:101 0-15\r\n"+
			"a=sendrecv\r\n",
		origin, localIP, localIP,
		localPort, payloadType,
		payloadType, codecName,
	))
}
