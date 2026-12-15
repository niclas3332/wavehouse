package cast

import (
	"context"
	"errors"

	"github.com/niclas3332/wavehouse/internal/library"
)

// Output plays songs on one speaker. Load prepares a song from a position
// and leaves it paused; Resume starts the sound.
type Output interface {
	Load(ctx context.Context, track library.Track, file string, fromMs int) error
	Pause(ctx context.Context) error
	Resume(ctx context.Context) error
	Seek(ctx context.Context, ms int) error
	SetVolume(ctx context.Context, v float64) error
	// Volume is the speaker's own volume (0…1), when it reports one.
	Volume(ctx context.Context) (float64, bool)
	Events() <-chan OutputEvent
	Close()
}

// PinOutput is an output that can pair with a code shown on the speaker.
type PinOutput interface {
	SubmitPin(code string)
}

// OutputEvent is something the speaker reports. Kind is one of:
//   - position: where the song is now (PositionMs), about every second
//   - ended: the song played to its end
//   - volume: the volume was changed on the speaker (Volume)
//   - takeover: another app took the speaker
//   - pin: the speaker shows a code that the user has to enter
//   - error: the speaker failed (Err)
//   - dropped: one speaker of a group left (Name); the others play on
//   - volumes: the volume of each speaker of a group (Volumes, 0…1 by id)
type OutputEvent struct {
	Kind       string
	PositionMs int
	Volume     float64
	Err        error
	Name       string
	Volumes    map[string]float64
}

// GroupOutput plays on several speakers that each have their own volume.
type GroupOutput interface {
	// SetSpeakerVolume sets the volume (0…1) of one speaker of the group.
	SetSpeakerVolume(ctx context.Context, speakerID string, v float64) error
}

// ErrPairing marks an error of the pairing with the speaker (wrong code, or
// the pairing was removed on the speaker); trying again does not help.
var ErrPairing = errors.New("pairing with the speaker failed")
