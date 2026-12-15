// Ported from saundo (github.com/4202217/saundo, GPL-3.0-only), commit 9be3595.

package sender

import (
	"testing"

	raopio "github.com/niclas3332/wavehouse/internal/airplay/io"
)

type audioRecordIO struct {
	audio   [][]byte
	events  [][]byte
	control [][]byte
}

func (a *audioRecordIO) TCPConnect(raopio.TCPChannel, string, uint16) (uint64, error) {
	return 0, nil
}
func (a *audioRecordIO) TCPSend(ch raopio.TCPChannel, data []byte) error {
	if ch == raopio.TCPEvent {
		a.events = append(a.events, append([]byte(nil), data...))
	}
	return nil
}
func (a *audioRecordIO) TCPClose(raopio.TCPChannel, bool)             {}
func (a *audioRecordIO) UDPBind(ch raopio.UDPChannel) (uint16, error) { return 5000 + uint16(ch), nil }
func (a *audioRecordIO) UDPClose(raopio.UDPChannel)                   {}

func (a *audioRecordIO) UDPSend(ch raopio.UDPChannel, _ raopio.Endpoint, data []byte) error {
	switch ch {
	case raopio.UDPAudio:
		a.audio = append(a.audio, append([]byte(nil), data...))
	case raopio.UDPControl:
		a.control = append(a.control, append([]byte(nil), data...))
	}
	return nil
}

// TestEncryptFailureDropsThePacket pins the fail-closed audio path: a cipher
// error must not fall back to the plaintext payload.
func TestEncryptFailureDropsThePacket(t *testing.T) {
	io := &audioRecordIO{}
	s := New(io, Events{}, nil)
	s.state = StateStreaming
	s.hostIP = "192.168.1.20"
	s.serverPort = 7000
	s.ap2 = &ap2State{encryptAudio: true, audioKey: []byte{1, 2, 3}}

	s.sendAudioPacket()

	if len(io.audio) != 0 {
		t.Fatalf("audio datagrams = %d, want 0 after a cipher error", len(io.audio))
	}
	if s.encryptErrors != 1 || s.sendErrors != 0 || s.sentBlocks != 0 {
		t.Fatalf("counters = encrypt %d, send %d, sent %d", s.encryptErrors, s.sendErrors, s.sentBlocks)
	}
	if s.seq != 1 || s.framesSent != framesPerPacket {
		t.Fatalf("timeline = seq %d, frames %d, want 1 and %d", s.seq, s.framesSent, framesPerPacket)
	}
	if s.ap2.audioNonce != 0 {
		t.Fatalf("audio nonce = %d, want 0 after a dropped packet", s.ap2.audioNonce)
	}

	s.ap2.audioKey = make([]byte, 32)
	s.sendAudioPacket()

	if len(io.audio) != 1 {
		t.Fatalf("audio datagrams = %d after a valid key, want 1", len(io.audio))
	}
	if s.encryptErrors != 1 || s.sentBlocks != 1 {
		t.Fatalf("counters after recovery = encrypt %d, sent %d", s.encryptErrors, s.sentBlocks)
	}
}

// TestPersistentEncryptFailureEndsTheSession pins the burst limit: a key that
// stops working must fail the session instead of leaving an unrecoverable
// sequence gap and a connected but silent receiver.
func TestPersistentEncryptFailureEndsTheSession(t *testing.T) {
	closed := 0
	s := New(&audioRecordIO{}, Events{Closed: func() { closed++ }}, nil)
	s.state = StateStreaming
	s.ap2 = &ap2State{encryptAudio: true, audioKey: []byte{1, 2, 3}}

	for i := 0; i < maxConsecutiveEncryptFailures; i++ {
		s.sendAudioPacket()
	}
	if s.State() != StateIdle {
		t.Fatalf("state = %s, want idle after %d encrypt failures", s.State(), maxConsecutiveEncryptFailures)
	}
	if closed != 1 {
		t.Fatalf("closed events = %d, want 1", closed)
	}
}

// TestAFailedSessionReportsTheTeardownOnce pins fail's idempotence: the pacer
// burst keeps sending after the first failure, and every later packet hits the
// same wiped key. Those later failures must not report the teardown again.
func TestAFailedSessionReportsTheTeardownOnce(t *testing.T) {
	closed, failed := 0, 0
	s := New(&audioRecordIO{}, Events{
		Closed: func() { closed++ },
		Launched: func(ok bool, _ string) {
			if !ok {
				failed++
			}
		},
	}, nil)
	s.state = StateStreaming
	s.ap2 = &ap2State{encryptAudio: true, audioKey: []byte{1, 2, 3}}

	for i := 0; i < maxConsecutiveEncryptFailures; i++ {
		s.sendAudioPacket()
	}
	// The rest of the same burst.
	for i := 0; i < maxPacketsPerTick; i++ {
		s.sendAudioPacket()
	}

	if closed != 1 {
		t.Fatalf("closed events = %d, want 1", closed)
	}
	if failed != 0 {
		t.Fatalf("launch-failed events = %d, want 0 for a streaming session", failed)
	}
}
