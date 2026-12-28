package engine

import (
	"strconv"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/status"
)

// The headset: the keys and dials with a "headset" object.
//
// The output key shows the battery, the Bluetooth mode and when the
// headset is off. Its status tells if the headset is the active setup.
//
// While the headset is the active setup, the switch on the headset wins
// over the mic key:
//   - When the switch mutes the mic, tally also mutes the default input
//     of the sound server, so the desktop shows it muted.
//   - When the switch unmutes the mic, tally also unmutes the default
//     input, even if a press on the deck muted it. So one push on the
//     headset always makes the mic live.
//   - While the switch mutes the mic, a press of the mic key or of the
//     mic dial does nothing. The mic key flashes PRESS ON HEADSET.
//
// tally acts only on a change of the switch that it sees. A headset that
// comes on with the switch open does not unmute the input: only a mute
// is safe to do without a push. When the headset becomes the active
// setup while the switch mutes the mic, tally mutes the input.

// headsetState is the engine's view of the headset.
type headsetState struct {
	now provider.HeadsetState
	// last is the last known position of the switch: never MicUnknown
	// after the first known one.
	last provider.MicSwitch
	// active tells that the output key's status picks the headset's
	// setup, as last drawn.
	active bool
	// output and mic are the keys with these roles, or nil.
	output, mic *commandKey
}

// Headset tells the engine the new state of the headset. It never
// blocks and is safe from any goroutine.
func (e *Engine) Headset(s provider.HeadsetState) { e.post(func() { e.headset(s) }) }

func (e *Engine) headset(s provider.HeadsetState) {
	h := &e.hs
	prev := h.now
	h.now = s
	if s.Mic != provider.MicUnknown {
		last := h.last
		h.last = s.Mic
		if h.active {
			switch {
			case s.Mic == provider.MicMuted && last != provider.MicMuted:
				e.setSourceMute(true, "the headset switch muted the mic")
			case s.Mic == provider.MicLive && last == provider.MicMuted:
				e.setSourceMute(false, "the headset switch unmuted the mic")
			}
		}
	}
	if prev.Present != s.Present {
		if s.Present {
			e.log("headset: the dongle is there")
		} else {
			e.log("headset: the dongle is gone")
		}
	}
	if h.output != nil {
		h.output.draw()
	}
	if h.mic != nil {
		h.mic.draw()
	}
}

// headsetStatus takes a new status of the output key: it tells if the
// headset is the active setup.
func (e *Engine) headsetStatus(stdout string) {
	h := &e.hs
	active := status.HeadsetActive(h.output.k, stdout)
	if active == h.active {
		return
	}
	h.active = active
	if active && h.now.Mic == provider.MicMuted {
		e.setSourceMute(true, "the headset is the active setup, and its switch mutes the mic")
	}
	if h.mic != nil {
		h.mic.draw()
	}
}

// micLocked tells if a press must not change the mute of the mic: the
// headset is the active setup and its switch mutes the mic.
func (e *Engine) micLocked() bool {
	h := &e.hs
	return h.active && h.now.Present && h.now.Connected && h.now.Mic == provider.MicMuted
}

// refuseMicPress flashes the mic key when its switch mutes the mic. It
// tells if it did: the press must then do nothing.
func (e *Engine) refuseMicPress(what string) bool {
	if !e.micLocked() {
		return false
	}
	e.log(what + ": the headset switch mutes the mic; push it on the headset")
	if e.hs.mic != nil {
		e.hs.mic.flash.warn()
	}
	return true
}

// setSourceMute mutes or unmutes the default input, and then runs the
// status of the mic key and of the mic dials again. A failure shows on
// the mic key.
func (e *Engine) setSourceMute(muted bool, why string) {
	word := "unmute"
	if muted {
		word = "mute"
	}
	if e.d.Mute == nil {
		e.log("headset: " + why + "; cannot " + word + " the default input on this system")
		return
	}
	e.log("headset: " + why + "; " + word + " the default input")
	m, ctx := e.d.Mute, e.ctx
	e.spawn(func() func() {
		err := m.SetSourceMute(ctx, muted)
		return func() {
			if err != nil {
				e.log("headset: cannot " + word + " the default input: " + err.Error())
			}
			if mic := e.hs.mic; mic != nil {
				if err != nil {
					mic.w.warn()
				}
				mic.refresh.run(nil)
			}
			for _, d := range e.dials {
				if d != nil && d.d.Headset.Role == config.HeadsetMic {
					d.refresh.run(nil)
				}
			}
		}
	})
}

func keyName(i int) string { return "key " + strconv.Itoa(i) }
