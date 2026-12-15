// Ported from saundo (github.com/4202217/saundo, GPL-3.0-only), commit 9be3595.

package sender

import (
	"bytes"
	"encoding/binary"
	"math"
	"strings"
	"time"

	"github.com/niclas3332/wavehouse/internal/airplay/crypto"
	raopio "github.com/niclas3332/wavehouse/internal/airplay/io"
	"github.com/niclas3332/wavehouse/internal/audio/resample"
	"github.com/niclas3332/wavehouse/internal/audio/ring"
)

// eventBodyHook is a test hook for live probes. Production leaves it nil.
var eventBodyHook func(firstLine, contentType string, body []byte)

// maxPendingRequests bounds the unacknowledged-request queue. A receiver
// that stops answering must not grow it without bound; a full queue drops
// the oldest entry and later CSeq matching resyncs.
const maxPendingRequests = 32

// eventDecryptFailLimit is the consecutive event-channel decrypt failures
// after which the session fails: a TCP tag failure means the keys or the
// counter are truly out of sync and will not self-heal.
const eventDecryptFailLimit = 8

const volumeQueryTimeout = 3 * time.Second

func (s *Sender) rtspURI() string {
	return "rtsp://" + s.localIP + "/" + utoa(uint64(s.sessionID))
}

func (s *Sender) sendRequest(method, uri, contentType, body string, extra []header) {
	var b strings.Builder
	b.WriteString(method)
	b.WriteByte(' ')
	b.WriteString(uri)
	b.WriteString(" RTSP/1.0\r\n")
	b.WriteString("CSeq: ")
	cseq := s.cseq
	b.WriteString(itoa(cseq))
	b.WriteString("\r\n")
	s.cseq++
	b.WriteString("User-Agent: " + clientUserAgent + "\r\n")
	b.WriteString("DACP-ID: " + s.dacpID + "\r\n")
	b.WriteString("Active-Remote: " + utoa(uint64(s.activeRemote)) + "\r\n")
	b.WriteString("Client-Instance: " + s.dacpID + "\r\n")
	b.WriteString("X-Apple-Client-Name: " + s.identity.Name + "\r\n")
	if s.digestNonce != "" && s.digestPassword != "" {
		b.WriteString("Authorization: " + crypto.DigestAuthResponse(
			method, uri, s.digestUsername(), s.digestRealm, s.digestPassword, s.digestNonce) + "\r\n")
	}
	for _, h := range extra {
		b.WriteString(h.key + ": " + h.value + "\r\n")
	}
	if contentType != "" {
		b.WriteString("Content-Type: " + contentType + "\r\n")
	}
	if body != "" {
		b.WriteString("Content-Length: " + itoa(len(body)) + "\r\n")
	}
	b.WriteString("\r\n")
	b.WriteString(body)

	label := method
	if strings.HasPrefix(uri, "/") {
		label += " " + uri
	}
	if contentType != "" {
		label += " " + contentType
	}
	if len(body) > 0 {
		label += " (" + itoa(len(body)) + " B)"
	}
	s.pending = append(s.pending, pendingReq{method: method, uri: uri, cseq: cseq, label: label})
	if len(s.pending) > maxPendingRequests {
		s.warn("dropping the oldest unacknowledged request (%s)", s.pending[0].describe())
		s.pending = s.pending[1:]
	}
	s.writeRTSP([]byte(b.String()))
	if s.state == StateHandshake || s.state == StatePairing {
		s.timeout.arm(s.now())
	}
}

// writeRTSP encrypts the control channel after pair-verify. Each frame is
// [2-byte little-endian length][ciphertext][16-byte tag], chunked at 1024
// bytes, with the 2-byte length as AAD and an 8-byte little-endian counter.
func (s *Sender) writeRTSP(data []byte) {
	if !s.controlEncrypted || s.ap2 == nil {
		_ = s.io.TCPSend(raopio.TCPControl, data)
		return
	}
	var out bytes.Buffer
	for off := 0; off < len(data); {
		n := len(data) - off
		if n > 1024 {
			n = 1024
		}
		lp := [2]byte{byte(n), byte(n >> 8)}
		nonce := crypto.CounterNonce8(s.ctrlSendCtr)
		s.ctrlSendCtr++
		ct, err := crypto.ChaCha20Poly1305Encrypt(s.ap2.controlOut, nonce, data[off:off+n], lp[:])
		if err != nil {
			s.warn("control encrypt failed: %v", err)
			s.fail("Encrypted control channel failed")
			return
		}
		out.Write(lp[:])
		out.Write(ct)
		off += n
	}
	_ = s.io.TCPSend(raopio.TCPControl, out.Bytes())
}

func (s *Sender) onRTSPData(data []byte) {
	if !s.controlEncrypted || s.ap2 == nil {
		s.rxBuf = append(s.rxBuf, data...)
	} else {
		s.rtspEncBuf = append(s.rtspEncBuf, data...)
		for len(s.rtspEncBuf) >= 2 {
			n := int(binary.LittleEndian.Uint16(s.rtspEncBuf[:2]))
			need := 2 + n + 16
			if len(s.rtspEncBuf) < need {
				break
			}
			lp := s.rtspEncBuf[:2]
			nonce := crypto.CounterNonce8(s.ctrlRecvCtr)
			s.ctrlRecvCtr++
			plain, err := crypto.ChaCha20Poly1305Decrypt(s.ap2.controlIn, nonce, s.rtspEncBuf[2:need], lp)
			if err != nil {
				s.fail("Encrypted control channel authentication failed")
				return
			}
			s.rxBuf = append(s.rxBuf, plain...)
			s.rtspEncBuf = s.rtspEncBuf[need:]
		}
	}
	if len(s.rxBuf) > 4*1024*1024 {
		s.fail("Oversized RTSP response from the receiver")
		return
	}
	for {
		headEnd := bytes.Index(s.rxBuf, []byte("\r\n\r\n"))
		if headEnd < 0 {
			return
		}
		head := string(s.rxBuf[:headEnd])
		lines := strings.Split(head, "\n")
		headers := make(map[string]string, len(lines))
		for _, line := range lines[1:] {
			line = trimASCII(line)
			colon := strings.IndexByte(line, ':')
			if colon <= 0 {
				continue
			}
			headers[trimASCII(lowerASCII(line[:colon]))] = trimASCII(line[colon+1:])
		}
		contentLen, contentLenOK := contentLengthOf(headers)
		if !contentLenOK {
			// An unreadable length is a broken stream, not an empty body:
			// continuing would parse the body as the next response.
			s.fail("RTSP response carried an unreadable Content-Length")
			return
		}
		// Compare against the remaining bytes before adding: a length near
		// MaxInt would overflow the frame end and slice with a negative index.
		if contentLen > len(s.rxBuf)-(headEnd+4) {
			return
		}
		total := headEnd + 4 + contentLen
		statusLine := trimASCII("")
		if len(lines) > 0 {
			statusLine = trimASCII(lines[0])
		}
		body := string(s.rxBuf[headEnd+4 : total])
		s.rxBuf = s.rxBuf[total:]

		isRTSP := strings.HasPrefix(statusLine, "RTSP/")
		isHTTP := strings.HasPrefix(statusLine, "HTTP/")
		if !isRTSP && !isHTTP {
			s.info("ignoring server request %q", statusLine)
			continue
		}
		parts := strings.Split(statusLine, " ")
		code := 0
		if len(parts) > 1 {
			code = toInt(parts[1])
		}
		if len(s.pending) == 0 {
			s.warn("unexpected response (code %d)", code)
			continue
		}
		p, matched := s.takePending(headerValue(headers, "cseq"))
		if !matched {
			s.warn("response CSeq %q matches no pending request (code %d), dropping it",
				headerValue(headers, "cseq"), code)
			continue
		}
		s.info("reply %q for %s", statusLine, p.describe())
		switch {
		case p.http && code == 401 && (p.replay != nil || p.authRetry):
			s.handleAP2DigestChallenge(p, headers)
		case p.http:
			s.onPairingResponse(code, headers, body)
		default:
			s.handleResponse(p, code, headers, body)
		}
		if s.state == StateIdle {
			return
		}
	}
}

// takePending matches a reply against the queued requests by CSeq. A reply
// without a CSeq header falls back to FIFO order, which is what the pairing
// POSTs — the only requests that carry no CSeq — rely on. A reply whose CSeq
// matches nothing keeps the queue intact and is dropped: one misplaced reply
// must not shift every later reply onto the wrong handler.
func (s *Sender) takePending(cseqHeader string) (pendingReq, bool) {
	if cseqHeader == "" {
		p := s.pending[0]
		s.pending = s.pending[1:]
		return p, true
	}
	cseq, ok := toIntOK(cseqHeader)
	if !ok {
		return pendingReq{}, false
	}
	for i := range s.pending {
		if s.pending[i].cseq != cseq {
			continue
		}
		p := s.pending[i]
		if i > 0 {
			s.warn("dropping %d unanswered request(s) older than CSeq %d", i, cseq)
		}
		s.pending = s.pending[i+1:]
		return p, true
	}
	return pendingReq{}, false
}

// digestUsername picks the user the receiver expects in the digest response:
// the AirPlay realm uses "AirPlay", RAOP receivers use "iTunes".
func (s *Sender) digestUsername() string {
	if strings.EqualFold(s.digestRealm, "raop") {
		return "iTunes"
	}
	return "AirPlay"
}

func parseDigestChallenge(wa string) (realm, nonce string) {
	extract := func(key string) string {
		k := strings.Index(lowerASCII(wa), key)
		if k < 0 {
			return ""
		}
		q1 := strings.IndexByte(wa[k:], '"')
		if q1 < 0 {
			return ""
		}
		q1 += k
		q2 := strings.IndexByte(wa[q1+1:], '"')
		if q2 < 0 {
			return ""
		}
		return wa[q1+1 : q1+1+q2]
	}
	return extract("realm="), extract("nonce=")
}

// handleAP2DigestChallenge answers a 401 on an AP2 request: the challenge is
// HTTP Digest, so the request is replayed with an Authorization header. A 401
// on the replay itself fails rather than looping.
func (s *Sender) handleAP2DigestChallenge(p pendingReq, headers map[string]string) {
	if s.digestPassword == "" {
		s.passwordRejected = true
		s.fail(fmtError("%s requires the receiver's AirPlay password. Save it in the app's settings for this receiver, then connect again.", s.name))
		return
	}
	if p.authRetry || p.replay == nil {
		s.passwordRejected = true
		s.fail("The password was not accepted by the device")
		return
	}
	realm, nonce := parseDigestChallenge(headerValue(headers, "www-authenticate"))
	if realm == "" || nonce == "" {
		s.fail("The device password challenge could not be parsed")
		return
	}
	s.digestRealm, s.digestNonce = realm, nonce
	s.info("digest challenge, re-sending %s with auth", p.method)
	p.replay()
}

func (s *Sender) handleResponse(p pendingReq, code int, headers map[string]string, body string) {
	switch p.method {
	case "SET_PARAMETER":
		if code != 200 {
			s.warn("SET_PARAMETER rejected (%d)", code)
		}
		return
	case "POST":
		if p.uri != "/feedback" {
			if code != 200 {
				s.warn("POST %s rejected (%d)", p.uri, code)
			}
			return
		}
		if s.events.FeedbackBody != nil {
			s.events.FeedbackBody([]byte(body))
		}
		if code == 200 {
			if !s.feedback.active {
				s.feedback.interval = feedbackInterval
				s.feedback.arm(s.now())
			}
		} else {
			s.feedback.disarm()
			s.info("/feedback not supported (%d), keep-alive disabled", code)
		}
		return
	case "FEEDBACK", "TEARDOWN", "GET":
		if p.method == "FEEDBACK" && s.events.FeedbackBody != nil {
			s.events.FeedbackBody([]byte(body))
		}
		return
	}

	if code == 401 {
		if s.digestPassword == "" {
			s.passwordRejected = true
			s.fail("The device requires a password")
			return
		}
		if s.digestRetried {
			s.passwordRejected = true
			s.fail("The password was not accepted by the device")
			return
		}
		wa := headerValue(headers, "www-authenticate")
		s.digestRealm, s.digestNonce = parseDigestChallenge(wa)
		if s.digestNonce == "" {
			s.fail("The device password challenge could not be parsed")
			return
		}
		s.digestRetried = true
		s.info("digest challenge, re-sending %s with auth", p.method)
		switch p.method {
		case "OPTIONS":
			s.sendOptions()
		case "ANNOUNCE":
			s.sendAnnounce()
		case "SETUP":
			s.sendSetup()
		case "RECORD":
			s.sendRecord()
		default:
			s.fail("The device password was required at an unexpected step")
		}
		return
	}

	if code < 200 || code >= 300 {
		if s.state == StateStreaming && (p.method == "RECORD" || p.method == "FLUSH") {
			s.info("%s not accepted (%d), non-fatal on AP2 realtime", p.method, code)
			return
		}
		s.fail(fmtError("Device refused %s (%d)", p.method, code))
		return
	}

	switch p.method {
	case "OPTIONS":
		s.sendAnnounce()
	case "ANNOUNCE":
		s.sendSetup()
	case "SETUP":
		transport := headerValue(headers, "transport")
		s.serverPort, s.controlPort, s.timingPort = 0, 0, 0
		for _, opt := range strings.Split(transport, ";") {
			eq := strings.IndexByte(opt, '=')
			if eq <= 0 {
				continue
			}
			key := trimASCII(opt[:eq])
			val := toUInt16(opt[eq+1:])
			switch key {
			case "server_port":
				s.serverPort = val
			case "control_port":
				s.controlPort = val
			case "timing_port":
				s.timingPort = val
			}
		}
		s.rtspSession = headerValue(headers, "session")
		if s.rtspSession == "" {
			s.rtspSession = "1"
		}
		if s.serverPort == 0 {
			s.fail("SETUP reply carried no server_port")
			return
		}
		s.info("remote ports: server=%d control=%d timing=%d", s.serverPort, s.controlPort, s.timingPort)
		s.sendRecord()
	case "RECORD":
		if s.state != StateStreaming {
			s.readyToStream()
		}
	case "FLUSH":
	}
}

func (s *Sender) sendOptions() {
	s.sendRequest("OPTIONS", "*", "", "", nil)
}

func (s *Sender) sendAnnounce() {
	sdp := "v=0\r\n" +
		"o=iTunes " + utoa(uint64(s.sessionID)) + " 0 IN IP4 " + s.localIP + "\r\n" +
		"s=iTunes\r\n" +
		"c=IN IP4 " + s.hostIP + "\r\n" +
		"t=0 0\r\n" +
		"m=audio 0 RTP/AVP 96\r\n" +
		"a=rtpmap:96 L16/44100/2\r\n" +
		"a=fmtp:96 352 0 16 40 10 14 2 255 0 0 44100\r\n"
	s.sendRequest("ANNOUNCE", s.rtspURI(), "application/sdp", sdp, nil)
}

func (s *Sender) sendSetup() {
	transport := "RTP/AVP/UDP;unicast;interleaved=0-1;mode=record;control_port=" +
		utoa(uint64(s.localControl)) + ";timing_port=" + utoa(uint64(s.localTiming))
	s.sendRequest("SETUP", s.rtspURI(), "", "", []header{{"Transport", transport}})
}

func (s *Sender) sendRecord() {
	rtpInfo := "seq=" + utoa(uint64(s.seq)) + ";rtptime=" + utoa(uint64(s.rtpTime32()))
	extra := []header{{"Range", "npt=0-"}, {"RTP-Info", rtpInfo}}
	if s.rtspSession != "" {
		extra = append(extra, header{"Session", s.rtspSession})
	}
	s.sendRequest("RECORD", s.rtspURI(), "", "", extra)
}

// onEventData decrypts and answers the reverse event channel. The response
// must carry only Server and CSeq: any other header corrupts the receiver's
// realtime timeline.
func (s *Sender) onEventData(data []byte) {
	if s.state == StateIdle {
		return
	}
	if s.ap2 == nil || len(s.ap2.eventIn) != 32 || len(s.ap2.eventOut) != 32 {
		return
	}
	s.eventEncBuf = append(s.eventEncBuf, data...)
	for len(s.eventEncBuf) >= 2 {
		n := int(binary.LittleEndian.Uint16(s.eventEncBuf[:2]))
		need := 2 + n + 16
		if len(s.eventEncBuf) < need {
			break
		}
		lp := s.eventEncBuf[:2]
		nonce := crypto.CounterNonce8(s.eventRecvCtr)
		s.eventRecvCtr++
		plain, err := crypto.ChaCha20Poly1305Decrypt(s.ap2.eventIn, nonce, s.eventEncBuf[2:need], lp)
		if err != nil {
			// The counter already advanced with the receiver's, so the next
			// coalesced frame is still decryptable. Drop only this frame
			// instead of the rest of the batch — but a stream that never
			// decrypts again is a lost channel, not a hiccup: fail instead
			// of running mute until the receiver tears down.
			s.eventDecryptFails++
			s.warn("event-channel decrypt failed, dropping frame (%d consecutive)",
				s.eventDecryptFails)
			s.eventEncBuf = s.eventEncBuf[need:]
			if s.eventDecryptFails >= eventDecryptFailLimit {
				s.fail("The event channel lost its decryption sync")
				return
			}
			continue
		}
		s.eventDecryptFails = 0
		s.eventPlain = append(s.eventPlain, plain...)
		s.eventEncBuf = s.eventEncBuf[need:]
	}
	if len(s.eventPlain) > 4*1024*1024 {
		s.eventPlain = s.eventPlain[:0]
		return
	}
	for {
		headEnd := bytes.Index(s.eventPlain, []byte("\r\n\r\n"))
		if headEnd < 0 {
			return
		}
		contentLen := 0
		contentLenOK := true
		cseq := ""
		contentType := ""
		for _, line := range strings.Split(string(s.eventPlain[:headEnd]), "\n") {
			line = trimASCII(line)
			colon := strings.IndexByte(line, ':')
			if colon <= 0 {
				continue
			}
			switch trimASCII(lowerASCII(line[:colon])) {
			case "content-length":
				n, ok := toIntOK(line[colon+1:])
				if !ok {
					contentLenOK = false
				} else {
					// A negative value parses but lies about the frame;
					// clamping keeps the stream parseable.
					if n < 0 {
						n = 0
					}
					contentLen = n
				}
			case "cseq":
				cseq = trimASCII(line[colon+1:])
			case "content-type":
				contentType = trimASCII(line[colon+1:])
			}
		}
		if !contentLenOK {
			// An unreadable length is a broken stream, not an empty body.
			s.fail("The event channel carried an unreadable Content-Length")
			return
		}
		// Compare against the remaining bytes before adding: a length near
		// MaxInt would overflow the frame end and slice with a negative index.
		if contentLen > len(s.eventPlain)-(headEnd+4) {
			return
		}
		total := headEnd + 4 + contentLen
		firstLine := strings.SplitN(string(s.eventPlain[:headEnd]), "\r\n", 2)[0]
		if firstLine != "" {
			s.info("event request %q", firstLine)
		}
		if eventBodyHook != nil {
			body := append([]byte(nil), s.eventPlain[headEnd+4:total]...)
			eventBodyHook(firstLine, contentType, body)
		}
		s.eventPlain = s.eventPlain[total:]

		resp := "RTSP/1.0 200 OK\r\nServer: " + serverUserAgent + "\r\n"
		if cseq != "" {
			resp += "CSeq: " + cseq + "\r\n"
		}
		resp += "\r\n"
		lp := [2]byte{byte(len(resp)), byte(len(resp) >> 8)}
		nonce := crypto.CounterNonce8(s.eventSendCtr)
		s.eventSendCtr++
		ct, err := crypto.ChaCha20Poly1305Encrypt(s.ap2.eventOut, nonce, []byte(resp), lp[:])
		if err != nil {
			s.warn("event-channel encrypt failed: %v", err)
			return
		}
		out := append([]byte{lp[0], lp[1]}, ct...)
		_ = s.io.TCPSend(raopio.TCPEvent, out)
	}
}

// onVolumePoll refreshes the receiver's own volume: AirPlay 2 receivers
// update `initialVolume` in GET /info as their hardware volume moves. A poll
// whose reply never arrives is recovered after volumeQueryTimeout, so one
// lost reply cannot stall the poll for the rest of the session.
func (s *Sender) onVolumePoll() {
	if s.state != StateStreaming || !s.airplay2 {
		return
	}
	if s.volQuery {
		if s.now().Sub(s.volQueryAt) < volumeQueryTimeout {
			return
		}
		s.warn("volume poll timed out, retrying")
	}
	s.volQuery = true
	s.volQueryAt = s.now()
	s.sendAP2RTSP("GET", "/info", "", nil)
}

func (s *Sender) handleVolumeReply(body []byte) {
	s.volQuery = false
	if s.state != StateStreaming {
		return
	}
	root, err := crypto.Decode(body)
	if err != nil {
		return
	}
	m, ok := root.(map[string]any)
	if !ok {
		return
	}
	v, ok := plistRealOK(m, "initialVolume")
	if !ok {
		// An absent or unreadable field means the receiver's volume is
		// unknown, not zero: keep the last value instead of overwriting it.
		return
	}
	db, usable := volumeDBInRange(v)
	if !usable {
		// A positive level is not expressible on this protocol; keep the
		// last value instead of reporting full scale.
		return
	}
	pct := float64(volPercentFromDB(db))
	if s.receiverVol >= 0 && pct == float64(s.receiverVol) {
		return
	}
	s.receiverVol = int(pct)
	s.info("receiver reports volume %d%%", int(pct))
	if s.events.VolumeChanged != nil {
		s.events.VolumeChanged(pct)
	}
}

// volPercentFromDB converts AirPlay dBFS to a 0..100 percent like pyatv's
// pct_to_dbfs inverse: 0 dB is full volume and anything at or below -30 dB is
// mute.
func volPercentFromDB(db float64) int {
	if db >= 0 {
		return 100
	}
	if db <= -30 {
		return 0
	}
	pct := int((db + 30) / 0.3)
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return pct
}

// volumeDBInRange folds a reported level into the AirPlay dBFS domain. The
// usable range is [-144, 0]: 0 dB is full scale and -144 is the mute sentinel.
// A level below the sentinel is a known mute and clamps to -144. A positive
// level is not expressible on this protocol and reads as unknown: turning a
// malformed report into 0 dB would be the fail-open this rule prevents.
func volumeDBInRange(db float64) (float64, bool) {
	if math.IsNaN(db) || math.IsInf(db, 0) {
		return 0, false
	}
	if db > 0 {
		return 0, false
	}
	if db < -144 {
		return -144, true
	}
	return db, true
}

// readyToStream runs when the receiver accepts the stream (RECORD on AP1,
// SETUP on AP2): it fixes the RTP latency and marks the member ready at the
// start gate. Playback starts from Tick, so a pair releases in one Tick.
func (s *Sender) readyToStream() {
	if s.streamAccepted {
		return
	}
	s.streamAccepted = true
	s.latency = uint32(s.nextLatencySamples)
	s.framesSent = 0
	s.firstAudio = true
	s.timeout.disarm()
	s.ptpWaitUntil = time.Time{}

	if s.startGate != nil {
		s.activeGate = s.startGate
	} else {
		var trim ring.Trimmer
		if s.ring != nil {
			trim = s.ring
		}
		s.activeGate = NewStartGate(StartGateConfig{
			Members: 1,
			Cushion: DefaultStartCushion,
			Trim:    trim,
		})
	}
	now := s.now()
	s.startWaitUntil = now.Add(startWaitTimeout)
	if err := s.activeGate.Arrive(now, s.inputRate); err != nil {
		s.fail(err.Error())
		return
	}
	s.awaitingStart = true
}

func (s *Sender) maybeBegin() {
	if !s.awaitingStart {
		return
	}
	now := s.now()
	if !s.startWaitUntil.IsZero() && now.After(s.startWaitUntil) {
		s.awaitingStart = false
		s.fail("Timed out waiting for every speaker to start together")
		return
	}
	epoch, ok := s.activeGate.Begin(now)
	if !ok {
		return
	}
	s.awaitingStart = false
	s.beginPlayback(epoch)
}

// beginPlayback arms the pacer and sync at the shared epoch. It recreates the
// resampler so the first popped sample is the ring's oldest surviving sample,
// not a staged leftover from a previous session.
func (s *Sender) beginPlayback(epoch time.Time) {
	s.clockStart = epoch
	s.startTs = ntp2ts(ntpAt(epoch), raopRate)
	s.framesSent = 0
	s.firstAudio = true
	s.resampler = resample.NewLinear(s.inputRate)
	s.setState(StateStreaming)
	s.timeout.disarm()
	s.ptpWaitUntil = time.Time{}
	if s.ptpClock != nil {
		s.sync.interval = 100 * time.Millisecond
	} else {
		s.sync.interval = time.Second
	}
	s.sendSyncPacket(true)
	now := s.now()
	s.sync.arm(now)

	if s.airplay2 && s.pendingVolume <= noVolume+1 {
		if s.ap2 != nil && s.ap2.hasInitial {
			// Start at the receiver's own volume instead of forcing 0 dB, so
			// connecting never jumps a quiet HomePod to full volume. An
			// unknown volume leaves pendingVolume at noVolume: no request goes
			// out and the receiver keeps whatever it has.
			s.pendingVolume = s.ap2.initialVol
		}
	}
	if s.pendingVolume > noVolume+1 {
		body := "volume: " + fixed6(s.pendingVolume)
		var vh []header
		if s.rtspSession != "" {
			vh = append(vh, header{"Session", s.rtspSession})
		}
		s.sendRequest("SET_PARAMETER", s.rtspURI(), "text/parameters", body, vh)
	}

	s.pacer.arm(now)
	for i := 0; i < s.prefill; i++ {
		s.sendAudioPacket()
	}
	if s.pauseWanted {
		s.applyPause(true)
	}
	if s.airplay2 {
		s.feedback.interval = ap2Feedback
		s.volumePoll.arm(now)
	} else {
		s.feedback.interval = feedbackInterval
		s.sendRequest("POST", "/feedback", "", "", nil)
	}
	s.feedback.arm(now)
	s.sendPlaybackState()
	s.sendMetadata()
	s.sendCover()
	s.info("streaming to %q, RTP %d frames/packet at %d Hz%s", s.name, framesPerPacket, raopRate,
		map[bool]string{true: " (encrypted)", false: ""}[s.ap2 != nil && s.ap2.encryptAudio])
	if s.events.Launched != nil {
		s.events.Launched(true, "")
	}
}

// InitialVolumePercent returns the receiver's volume from /info as a percent.
func (s *Sender) InitialVolumePercent() (float64, bool) {
	if s.ap2 == nil || !s.ap2.hasInitial {
		return 0, false
	}
	return float64(volPercentFromDB(s.ap2.initialVol)), true
}

// SetVolume sets the receiver volume in percent; 0 is AirPlay's mute sentinel.
func (s *Sender) SetVolume(pct float64) {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	dbfs := (pct*3 - 300) / 10
	if pct < 0.01 {
		dbfs = -144
	}
	s.pendingVolume = dbfs
	s.info("volume %.0f%% (%s dB), sent now: %v", pct, fixed6(dbfs), s.state == StateStreaming)
	if s.state == StateStreaming {
		body := "volume: " + fixed6(dbfs)
		var extra []header
		if s.rtspSession != "" {
			extra = append(extra, header{"Session", s.rtspSession})
		}
		s.sendRequest("SET_PARAMETER", s.rtspURI(), "text/parameters", body, extra)
	}
}

// SetNowPlaying pushes track metadata and the optional receiver cover over
// SET_PARAMETER. Empty fields are omitted.
func (s *Sender) SetNowPlaying(title, artist, album string, cover []byte, coverMIME string) {
	changed := title != s.npTitle || artist != s.npArtist || album != s.npAlbum ||
		!bytes.Equal(cover, s.mediaCover) || coverMIME != s.mediaCoverMIME
	s.npTitle, s.npArtist, s.npAlbum = title, artist, album
	s.mediaCover, s.mediaCoverMIME = cover, coverMIME
	if s.state == StateStreaming && changed {
		s.sendMetadata()
		s.sendCover()
	}
}

func (s *Sender) metadataHeaders() []header {
	rtpInfo := "seq=" + utoa(uint64(s.seq)) + ";rtptime=" + utoa(uint64(s.rtpTime32()))
	var hdr []header
	if s.rtspSession != "" {
		hdr = append(hdr, header{"Session", s.rtspSession})
	}
	hdr = append(hdr, header{"RTP-Info", rtpInfo})
	return hdr
}

func (s *Sender) sendMetadata() {
	if s.state != StateStreaming {
		return
	}
	if s.npTitle == "" && s.npArtist == "" && s.npAlbum == "" {
		return
	}
	hdr := s.metadataHeaders()
	var inner strings.Builder
	if s.npTitle != "" {
		inner.WriteString(dmapTag("minm", s.npTitle))
	}
	if s.npAlbum != "" {
		inner.WriteString(dmapTag("asal", s.npAlbum))
	}
	if s.npArtist != "" {
		inner.WriteString(dmapTag("asar", s.npArtist))
	}
	if inner.Len() > 0 {
		s.sendRequest("SET_PARAMETER", s.rtspURI(), "application/x-dmap-tagged",
			dmapTag("mlit", inner.String()), hdr)
	}
}
