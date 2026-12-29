// Package audiotest holds the fake sound server of the audio module,
// for the tests of the wiring. It writes to a testkit.Tape.
package audiotest

import (
	"context"
	"strconv"
	"sync"

	"github.com/danielbodart/tally/internal/modules/audio"
	"github.com/danielbodart/tally/internal/testkit"
)

// Audio is a fake sound server for the audio module. Its events never
// fire: the test fires the audio topic. The test sets the recording and
// the inputs, and the module gets them at once, on the test's goroutine,
// so a settle after the set sees them. A mute writes "mute input <bool>"
// to the tape.
type Audio struct {
	tape   *testkit.Tape
	mu     sync.Mutex
	rec    func(audio.Recording)
	inputs func(audio.Inputs)
}

// NewAudio gives an Audio that writes to tape.
func NewAudio(tape *testkit.Tape) *Audio { return &Audio{tape: tape} }

func (a *Audio) Changes(context.Context, func()) {}

func (a *Audio) Recording(_ context.Context, tell func(audio.Recording)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.rec = tell
}

func (a *Audio) Inputs(_ context.Context, tell func(audio.Inputs)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.inputs = tell
}

// SetRecording tells the module a recording state. Before the module
// follows the recording, it does nothing.
func (a *Audio) SetRecording(r audio.Recording) {
	a.mu.Lock()
	tell := a.rec
	a.mu.Unlock()
	if tell != nil {
		tell(r)
	}
}

// SetInputs tells the module the inputs. Before the module follows the
// inputs, it does nothing.
func (a *Audio) SetInputs(in audio.Inputs) {
	a.mu.Lock()
	tell := a.inputs
	a.mu.Unlock()
	if tell != nil {
		tell(in)
	}
}

func (a *Audio) SetInputMute(_ context.Context, muted bool) error {
	a.tape.Write("mute input " + strconv.FormatBool(muted))
	return nil
}
