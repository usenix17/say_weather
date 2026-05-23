package sip

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"sync"
	"time"

	"github.com/emiago/sipgo"
	gosip "github.com/emiago/sipgo/sip"
	"github.com/pion/rtp"

	"github.com/starnix/call_weather/internal/audio"
	"github.com/starnix/call_weather/internal/config"
	"github.com/starnix/call_weather/internal/weather"
)

type portAllocator struct {
	mu   sync.Mutex
	next int
	min  int
	max  int
}

func newPortAllocator(min, max int) *portAllocator {
	return &portAllocator{next: min, min: min, max: max}
}

func (pa *portAllocator) Alloc() (int, *net.UDPConn, error) {
	pa.mu.Lock()
	defer pa.mu.Unlock()

	for range pa.max - pa.min + 1 {
		port := pa.next
		pa.next++
		if pa.next > pa.max {
			pa.next = pa.min
		}
		conn, err := net.ListenUDP("udp", &net.UDPAddr{Port: port})
		if err == nil {
			return port, conn, nil
		}
	}
	return 0, nil, fmt.Errorf("no RTP ports available in [%d,%d]", pa.min, pa.max)
}

// CallManager handles the INVITE → media → BYE lifecycle.
type CallManager struct {
	cfg         config.SIPConfig
	engine      *audio.Engine
	weatherCli  *weather.Client
	callers     map[string]string
	dialogCache *sipgo.DialogServerCache
	ports       *portAllocator
	localIP     string

	mu     sync.Mutex
	active map[string]context.CancelFunc
}

func newCallManager(
	cfg config.SIPConfig,
	engine *audio.Engine,
	weatherCli *weather.Client,
	callers map[string]string,
	client *sipgo.Client,
	contact gosip.ContactHeader,
	localIP string,
) *CallManager {
	return &CallManager{
		cfg:         cfg,
		engine:      engine,
		weatherCli:  weatherCli,
		callers:     callers,
		dialogCache: sipgo.NewDialogServerCache(client, contact),
		ports:       newPortAllocator(cfg.RTPPortMin, cfg.RTPPortMax),
		localIP:     localIP,
		active:      make(map[string]context.CancelFunc),
	}
}

func (cm *CallManager) HandleInvite(req *gosip.Request, tx gosip.ServerTransaction) {
	log := slog.With("call_id", req.CallID().Value(), "from", req.From().Value())
	log.Info("incoming INVITE")

	tx.Respond(gosip.NewResponseFromRequest(req, 100, "Trying", nil)) //nolint:errcheck

	session, err := cm.dialogCache.ReadInvite(req, tx)
	if err != nil {
		log.Error("ReadInvite failed", "err", err)
		tx.Respond(gosip.NewResponseFromRequest(req, 500, "Server Error", nil)) //nolint:errcheck
		return
	}

	offer, err := ParseOffer(req.Body())
	if err != nil {
		log.Error("SDP parse failed", "err", err)
		session.Respond(488, "Not Acceptable Here", nil) //nolint:errcheck
		return
	}

	codec := ChooseCodec(offer.Codecs)
	if codec < 0 {
		log.Error("no compatible codec", "offered", offer.Codecs)
		session.Respond(488, "Not Acceptable Here", nil) //nolint:errcheck
		return
	}

	// Determine which payload type carries DTMF telephone-event.
	dtmfPT := offer.TelephoneEventPT
	if dtmfPT < 0 {
		dtmfPT = audio.DTMFPayloadType // fall back to the standard 101
	}

	rtpPort, rtpConn, err := cm.ports.Alloc()
	if err != nil {
		log.Error("RTP port allocation failed", "err", err)
		session.Respond(503, "Service Unavailable", nil) //nolint:errcheck
		return
	}

	remoteRTP := &net.UDPAddr{IP: net.ParseIP(offer.RemoteIP), Port: offer.RemotePort}

	sdpAnswer := BuildAnswer(cm.localIP, rtpPort, codec)
	if err := session.RespondSDP(sdpAnswer); err != nil {
		log.Error("200 OK send failed", "err", err)
		rtpConn.Close()
		return
	}

	callID := req.CallID().Value()
	ctx, cancel := context.WithCancel(context.Background())

	cm.mu.Lock()
	cm.active[callID] = cancel
	cm.mu.Unlock()

	var defaultZip string
	if from := req.From(); from != nil {
		if callerNum := from.Address.User; callerNum != "" {
			defaultZip = cm.callers[callerNum]
		}
	}

	log.Info("call answered", "remote_rtp", remoteRTP, "local_rtp_port", rtpPort, "codec", codec)

	go func() {
		defer func() {
			cancel()
			rtpConn.Close()
			cm.mu.Lock()
			delete(cm.active, callID)
			cm.mu.Unlock()
			log.Info("call ended")
		}()

		// streamAudio returns true when the flow completed normally (not user BYE).
		if cm.streamAudio(ctx, rtpConn, remoteRTP, uint8(codec), uint8(dtmfPT), defaultZip) {
			byeCtx, byeCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer byeCancel()
			if err := session.Bye(byeCtx); err != nil {
				log.Warn("BYE send failed", "err", err)
			}
		}
	}()
}

func (cm *CallManager) HandleAck(req *gosip.Request, tx gosip.ServerTransaction) {
	if err := cm.dialogCache.ReadAck(req, tx); err != nil {
		slog.Debug("ReadAck error", "err", err, "call_id", req.CallID().Value())
	}
}

func (cm *CallManager) HandleBye(req *gosip.Request, tx gosip.ServerTransaction) {
	callID := req.CallID().Value()
	slog.Info("BYE received", "call_id", callID)

	if err := cm.dialogCache.ReadBye(req, tx); err != nil {
		slog.Warn("ReadBye error", "err", err, "call_id", callID)
	}

	cm.mu.Lock()
	if cancel, ok := cm.active[callID]; ok {
		cancel()
	}
	cm.mu.Unlock()
}

func (cm *CallManager) HandleOptions(req *gosip.Request, tx gosip.ServerTransaction) {
	tx.Respond(gosip.NewResponseFromRequest(req, 200, "OK", nil)) //nolint:errcheck
}

func (cm *CallManager) TerminateAll(ctx context.Context) {
	cm.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(cm.active))
	for _, c := range cm.active {
		cancels = append(cancels, c)
	}
	cm.mu.Unlock()
	for _, c := range cancels {
		c()
	}
}

// streamAudio drives the full media exchange for one call.
// Returns true if the call flow ended naturally (so the caller should send BYE),
// false if the context was cancelled first (remote already sent BYE).
func (cm *CallManager) streamAudio(
	ctx context.Context,
	conn *net.UDPConn,
	remote *net.UDPAddr,
	payloadType uint8,
	dtmfPT uint8,
	defaultZip string,
) (naturalEnd bool) {
	buf := &audio.AudioBuf{}
	dtmfCh := make(chan byte, 32)

	// Goroutine 1: receive RTP, extract DTMF telephone-event packets.
	go cm.receiveRTP(ctx, conn, dtmfPT, dtmfCh)

	// Goroutine 2: call-flow state machine writes prompts to buf, reads DTMF.
	flowDone := make(chan struct{})
	go func() {
		defer close(flowDone)
		cm.runCallFlow(ctx, buf, dtmfCh, defaultZip)
	}()

	// RTP sender: drain buf every 20 ms, send to remote.
	var (
		seqNum    = uint16(rand.Uint32())
		timestamp = rand.Uint32()
		ssrc      = rand.Uint32()
	)

	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return false
		case <-flowDone:
			// Let the remaining audio drain before closing.
			drainDeadline := time.After(5 * time.Second)
		drain:
			for {
				select {
				case <-drainDeadline:
					break drain
				case <-ticker.C:
					payload := buf.Read(audio.SamplesPerPacket)
					cm.sendRTPPacket(conn, remote, payload, payloadType, &seqNum, &timestamp, ssrc)
					if buf.Len() == 0 {
						break drain
					}
				}
			}
			return true
		case <-ticker.C:
			payload := buf.Read(audio.SamplesPerPacket)
			cm.sendRTPPacket(conn, remote, payload, payloadType, &seqNum, &timestamp, ssrc)
		}
	}
}

func (cm *CallManager) sendRTPPacket(
	conn *net.UDPConn,
	remote *net.UDPAddr,
	payload []byte,
	payloadType uint8,
	seqNum *uint16,
	timestamp *uint32,
	ssrc uint32,
) {
	pkt := rtp.Packet{
		Header: rtp.Header{
			Version:        2,
			PayloadType:    payloadType,
			SequenceNumber: *seqNum,
			Timestamp:      *timestamp,
			SSRC:           ssrc,
		},
		Payload: payload,
	}
	raw, err := pkt.Marshal()
	if err != nil {
		slog.Error("RTP marshal failed", "err", err)
		return
	}
	if _, err := conn.WriteTo(raw, remote); err != nil {
		slog.Warn("RTP write failed", "err", err)
	}
	*seqNum++
	*timestamp += audio.SamplesPerPacket
}

// receiveRTP reads incoming RTP packets and forwards DTMF end-events to dtmfCh.
// Deduplication is by RTP timestamp — RFC 2833 repeats end-event packets 3× with
// the same timestamp, so we fire only on the first occurrence.
func (cm *CallManager) receiveRTP(ctx context.Context, conn *net.UDPConn, dtmfPT uint8, dtmfCh chan<- byte) {
	buf := make([]byte, 1500)
	var lastFiredTS uint32 = 0
	var lastFiredDigit byte = 0

	for {
		if ctx.Err() != nil {
			return
		}
		conn.SetReadDeadline(time.Now().Add(50 * time.Millisecond)) //nolint:errcheck
		n, _, err := conn.ReadFrom(buf)
		if err != nil {
			continue
		}

		var pkt rtp.Packet
		if err := pkt.Unmarshal(buf[:n]); err != nil {
			continue
		}
		if pkt.Header.PayloadType != dtmfPT {
			continue
		}

		ev, ok := audio.DecodeDTMF(pkt.Payload)
		if !ok || !ev.End {
			continue
		}

		// Suppress duplicate end-event transmissions for the same key press.
		if pkt.Timestamp == lastFiredTS && ev.Digit == lastFiredDigit {
			continue
		}
		lastFiredTS = pkt.Timestamp
		lastFiredDigit = ev.Digit

		slog.Debug("DTMF digit received", "digit", string(ev.Digit))
		select {
		case dtmfCh <- ev.Digit:
		default:
		}
	}
}

// runCallFlow implements the IVR state machine. It writes audio to buf and
// reads DTMF digits from dtmfCh. Returns when the call is finished.
func (cm *CallManager) runCallFlow(ctx context.Context, buf *audio.AudioBuf, dtmfCh <-chan byte, defaultZip string) {
	// flushDTMF discards any digits queued before a new prompt begins,
	// so only digits pressed during or after the prompt count as input.
	flushDTMF := func() {
		for {
			select {
			case <-dtmfCh:
			default:
				return
			}
		}
	}

	playText := func(text string) {
		if ctx.Err() != nil {
			return
		}
		// Flush stale digits before writing new audio so that only
		// digits pressed during or after this prompt are captured.
		flushDTMF()
		pcm, err := audio.Synthesize(text)
		if err != nil {
			slog.Error("TTS failed", "err", err, "text", text)
			return
		}
		buf.Write(pcm)
		// Return immediately — collectDigits accepts input while audio plays.
	}

	// collectDigits waits for up to n digits, stopping early on '#'.
	// The first digit clears any remaining prompt audio (barge-in).
	// timeout is the response window *after* the current buffer finishes playing.
	collectDigits := func(n int, timeout time.Duration) string {
		result := make([]byte, 0, n)
		playback := time.Duration(buf.Len()) * 20 * time.Millisecond / audio.SamplesPerPacket
		deadline := time.After(playback + timeout)
		for len(result) < n {
			select {
			case d := <-dtmfCh:
				if d == '#' {
					return string(result)
				}
				buf.Clear() // barge-in: cut off remaining prompt audio
				result = append(result, d)
				buf.Write(cm.engine.ConfirmTone)
			case <-deadline:
				return string(result)
			case <-ctx.Done():
				return string(result)
			}
		}
		return string(result)
	}

	// askZip prompts for a zip code, offering the default if one is configured.
	// prefix is prepended to the prompt (e.g. "Welcome to the weather line. ").
	// Returns the chosen zip, or "" if ctx was cancelled.
	askZip := func(prefix string) string {
		if defaultZip != "" {
			playText(fmt.Sprintf(
				"%sPress 1 to hear the forecast for zip code %s, or press 2 to enter a different zip code.",
				prefix, weather.ZipPhrase(defaultZip),
			))
			if collectDigits(1, 15*time.Second) == "1" {
				return defaultZip
			}
			if ctx.Err() != nil {
				return ""
			}
			playText("Please enter your 5-digit zip code, then press pound.")
		} else {
			playText(prefix + "Please enter your 5-digit zip code, then press pound.")
		}
		for {
			zip := collectDigits(5, 30*time.Second)
			if ctx.Err() != nil {
				return ""
			}
			if len(zip) == 5 {
				return zip
			}
			playText("I did not receive a 5-digit zip code. Please try again.")
		}
	}

	zip := askZip("Welcome to the weather line. ")
	var lastConditions *weather.Conditions

	for {
		if ctx.Err() != nil || zip == "" {
			return
		}

		playText(fmt.Sprintf("Looking up weather for zip code %s.", weather.ZipPhrase(zip)))

		fetchCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		cond, err := cm.weatherCli.Fetch(fetchCtx, zip)
		cancel()

		if err != nil {
			slog.Warn("weather fetch failed", "zip", zip, "err", err)
			playText("Sorry, I could not retrieve the weather for that zip code. Please try again.")
			zip = askZip("")
			continue
		}
		lastConditions = cond
		playText(weather.BuildSpeech(cond))

	menu:
		for {
			if ctx.Err() != nil {
				return
			}
			playText("Press 1 to check another zip code. Press 2 to hear the forecast again. Press star to end the call.")
			choice := collectDigits(1, 15*time.Second)
			if ctx.Err() != nil {
				return
			}
			switch choice {
			case "1":
				zip = askZip("")
				break menu
			case "2":
				if lastConditions != nil {
					playText(weather.BuildSpeech(lastConditions))
				}
			default:
				playText("Thank you for using the weather line. Goodbye.")
				return
			}
		}
	}
}
