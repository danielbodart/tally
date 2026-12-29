package engine

import (
	"strings"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/internal/status"
)

// The headset: the keys and dials with a "headset" object.
//
// A balance dial with the role mix follows the ChatMix wheel of the
// headset: at each move of the wheel, tally turns the dial to the
// position of the wheel. Moves in a burst merge, as turns of the dial
// do. The dial still turns as before; the next move of the wheel wins.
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

//
// With pauseMedia on the output key, while the headset is the active
// setup: when the headset goes to Bluetooth mode, tally pauses the
// active player if it plays, and remembers that pause. When the headset
// comes out of Bluetooth mode and is still the active setup, tally plays
// that player again, but only if its pause still holds: the same player
// is the active one and it stayed paused. A play of the player between
// the two, another active player, another setup, or the headset going
// off makes tally forget the pause. tally never plays a player that it
// did not pause. The power of the headset does not pause or play.
//
// With autoSwitch on the output key: when the headset becomes usable
// (on, and not in Bluetooth mode), tally runs the "on" command; when it
// turns off, the "off" command. See autoSwitchAt. A plug or unplug of
// the dongle and the first state at the start do not switch. After the
// command, the keys and dials that follow the audio run their status
// again.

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
	// paused is the bus name of the player that tally paused, while that
	// pause holds, or "". sawPaused tells that a check after the pause
	// saw the player paused: a play after that is the user's.
	paused    string
	sawPaused bool
	// pauseGen counts the pauses, so that a late check of an old pause
	// changes nothing.
	pauseGen int
	// connecting tells that the headset connected while tally ran, and
	// did not tell its mode yet: autoSwitch then waits for the mode.
	connecting bool
}

// onDongle tells that the headset is on and plays the dongle's link.
func onDongle(s provider.HeadsetState) bool { return s.Present && s.Connected && !s.Bluetooth }

// pauses tells if the output key pauses the media.
func (h *headsetState) pauses() bool { return h.output != nil && h.output.k.Headset.PauseMedia }

// startHeadset subscribes to the player trigger when the output key
// pauses the media: each change of the player checks a pause that tally
// holds.
func (e *Engine) startHeadset() {
	if !e.hs.pauses() || e.d.Player == nil {
		return
	}
	e.listen(mediaTopic, e.checkPause)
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
	if s.Mix.Known && s.Mix != prev.Mix {
		for _, d := range e.dials {
			if d != nil && d.d.Headset.Role == config.HeadsetMix {
				d.turns.To(MixPosition(s.Mix, d.d.Headset.ChatRight))
			}
		}
	}
	if h.pauses() {
		switch {
		case onDongle(prev) && s.Present && s.Connected && s.Bluetooth:
			e.pauseMedia("the headset went to Bluetooth mode")
		case prev.Present && prev.Connected && prev.Bluetooth && onDongle(s):
			e.resumeMedia()
		case prev.Connected && !s.Connected && h.paused != "":
			e.log("headset: the headset is off; tally forgets its pause of " + mpName(h.paused))
			e.forgetPause()
		}
	}
	if h.output != nil {
		e.autoSwitchAt(prev, s)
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

// usable tells that the headset is on, plays the dongle's link, and
// told its mode since it connected.
func usable(s provider.HeadsetState) bool {
	return s.Present && s.Connected && s.ModeKnown && !s.Bluetooth
}

// autoSwitchAt runs the commands of autoSwitch at a change of the
// headset. "on" runs when the headset becomes usable: after a connect,
// once the mode is known and is not Bluetooth; or when Bluetooth mode
// ends while it is connected. A connect in Bluetooth mode does not
// switch. "off" runs when the headset leaves the connected state, in any
// mode. The first state of the dongle is no change. "on" runs also when
// the headset is already the active setup: the command does nothing
// then.
func (e *Engine) autoSwitchAt(prev, s provider.HeadsetState) {
	h := &e.hs
	a := h.output.k.Headset.AutoSwitch
	if !prev.Present || !s.Present {
		h.connecting = false
		return
	}
	if !prev.Connected && s.Connected {
		h.connecting = true
	}
	switch {
	case prev.Connected && !s.Connected:
		h.connecting = false
		if a.Off != nil {
			e.autoSwitch(a.Off, "the headset turned off")
		}
	case usable(s) && h.connecting:
		if a.On != nil {
			e.autoSwitch(a.On, "the headset turned on")
		}
	case usable(s) && prev.Connected && prev.ModeKnown && prev.Bluetooth:
		if a.On != nil {
			e.autoSwitch(a.On, "the headset left Bluetooth mode")
		}
	}
	// A connect counts only until its mode is known.
	if s.ModeKnown {
		h.connecting = false
	}
}

// autoSwitch runs a command of autoSwitch, and then the status of each
// key and dial that follows the audio, or uses the headset. A failure
// shows on the output key.
func (e *Engine) autoSwitch(argv config.Argv, why string) {
	e.log("headset: " + why + "; switch the setup: " + core.Show(argv))
	e.run(argv, func(r core.Result) {
		if r.Code != 0 {
			e.log(failure("headset: the switch", r))
			if out := e.hs.output; out != nil {
				out.w.warn()
			}
		}
		var bs []*binding
		for _, k := range e.keys {
			if c, ok := k.(*commandKey); ok && (c.k.Headset.Role != config.HeadsetNone || hasAudio(c.k.Refresh)) {
				bs = append(bs, c.src)
			}
		}
		for _, d := range e.dials {
			if d != nil && (d.d.Headset.Role == config.HeadsetMic || hasAudio(d.d.Refresh)) {
				bs = append(bs, d.src)
			}
		}
		refreshAll(bs...)
	})
}

// hasAudio tells if a refresh list has the audio trigger.
func hasAudio(ts []config.Trigger) bool {
	for _, t := range ts {
		if t.Topic == audioTopic {
			return true
		}
	}
	return false
}

// headsetStatus takes a new status of the output key: it tells if the
// headset is the active setup.
func (e *Engine) headsetStatus(s state.State) {
	h := &e.hs
	active := status.HeadsetActive(h.output.k, s)
	if active == h.active {
		return
	}
	h.active = active
	if !active && h.paused != "" {
		e.log("headset: another setup is active; tally forgets its pause of " + mpName(h.paused))
		e.forgetPause()
	}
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

// headsetHint tells which hint the output key flashes.
type headsetHint int

const (
	hintOff headsetHint = iota
	hintBluetooth
)

// refuseOutputPress flashes the output key when the dongle tells that a
// switch to the headset cannot work: the headset is off (HEADSET OFF), or
// it plays its Bluetooth link (BLUETOOTH MODE). It tells if it did: the
// press must then do nothing. With no data from the dongle, the press
// switches, so a fault of the dongle does not stop the switch.
func (e *Engine) refuseOutputPress(c *commandKey) bool {
	s := e.hs.now
	switch {
	case !s.Present:
		return false
	case !s.Connected:
		c.hint = hintOff
		e.log(c.e.keyName(c.i) + " press: the headset is off; tally does not switch to it")
	case s.Bluetooth:
		c.hint = hintBluetooth
		e.log(c.e.keyName(c.i) + " press: the headset is in Bluetooth mode; tally does not switch to it")
	default:
		return false
	}
	c.flash.warn()
	return true
}

// setSourceMute mutes or unmutes the default input with the audio
// module's action, and then runs the status of the mic key and of the
// mic dials again. A failure shows on the mic key.
func (e *Engine) setSourceMute(muted bool, why string) {
	word, action := "unmute", unmuteInput
	if muted {
		word, action = "mute", muteInput
	}
	e.amu.Lock()
	_, ok := e.actions[action]
	e.amu.Unlock()
	if !ok {
		e.log("headset: " + why + "; cannot " + word + " the default input on this system")
		return
	}
	e.log("headset: " + why + "; " + word + " the default input")
	e.do(core.ActionRef{Name: action}, func(r core.Result) {
		if r.Failed() {
			e.log("headset: cannot " + word + " the default input: " + r.Stderr)
		}
		var bs []*binding
		if mic := e.hs.mic; mic != nil {
			if r.Failed() {
				mic.w.warn()
			}
			bs = append(bs, mic.src)
		}
		for _, d := range e.dials {
			if d != nil && d.d.Headset.Role == config.HeadsetMic {
				bs = append(bs, d.src)
			}
		}
		refreshAll(bs...)
	})
}

// keyName names key i in the log: its id, else "key i".
func (e *Engine) keyName(i int) string { return e.cfg.KeySlot(i) }

// dialName names dial i in the log: its id, else "dial i".
func (e *Engine) dialName(i int) string { return e.cfg.DialSlot(i) }

// pauseMedia pauses the active player if it plays, while the headset is
// the active setup, and remembers the pause.
func (e *Engine) pauseMedia(why string) {
	h := &e.hs
	switch {
	case e.d.Player == nil:
		e.log("headset: " + why + "; cannot pause the player on this system")
		return
	case !h.active:
		e.log("headset: " + why + "; the headset is not the active setup, so tally does not pause the player")
		return
	}
	e.forgetPause()
	gen := h.pauseGen
	p, ctx := e.d.Player, e.ctx
	e.spawn(func() func() {
		bus, st, ok, err := p.Active(ctx)
		playing := err == nil && ok && st == "Playing"
		if playing {
			err = p.Pause(ctx, bus)
		}
		return func() {
			switch {
			case err != nil:
				e.log("headset: " + why + "; cannot pause the player: " + err.Error())
			case !playing:
				e.log("headset: " + why + "; nothing plays")
			default:
				e.log("headset: " + why + "; paused " + mpName(bus))
				if gen == h.pauseGen {
					h.paused, h.sawPaused = bus, false
				}
			}
		}
	})
}

// resumeMedia plays the player that tally paused, if the headset is the
// active setup and the pause still holds.
func (e *Engine) resumeMedia() {
	h := &e.hs
	bus := h.paused
	// Also a pause that runs now is not kept: the headset is back.
	e.forgetPause()
	if bus == "" || !h.active || e.d.Player == nil {
		return
	}
	p, ctx := e.d.Player, e.ctx
	e.spawn(func() func() {
		now, st, ok, err := p.Active(ctx)
		holds := err == nil && ok && now == bus && st == "Paused"
		if holds {
			err = p.Play(ctx, bus)
		}
		return func() {
			switch {
			case err != nil:
				e.log("headset: the headset is back; cannot play " + mpName(bus) + ": " + err.Error())
			case !holds:
				e.log("headset: the headset is back; the pause of " + mpName(bus) + " does not hold, so tally does not play it")
			default:
				e.log("headset: the headset is back; plays " + mpName(bus) + " again")
			}
		}
	})
}

// checkPause runs at a change of the player: tally forgets its pause when
// another player is the active one, or when the player plays after a
// check saw it paused.
func (e *Engine) checkPause() {
	h := &e.hs
	if h.paused == "" {
		return
	}
	gen, bus := h.pauseGen, h.paused
	p, ctx := e.d.Player, e.ctx
	e.spawn(func() func() {
		now, st, ok, err := p.Active(ctx)
		return func() {
			if err != nil || gen != h.pauseGen || h.paused != bus {
				return
			}
			switch {
			case !ok || now != bus:
				e.log("headset: another player is active; tally forgets its pause of " + mpName(bus))
				e.forgetPause()
			case st == "Paused":
				h.sawPaused = true
			case st == "Playing" && h.sawPaused:
				e.log("headset: " + mpName(bus) + " plays again; tally forgets its pause")
				e.forgetPause()
			}
		}
	})
}

func (e *Engine) forgetPause() {
	h := &e.hs
	h.paused, h.sawPaused = "", false
	h.pauseGen++
}

// mpName gives the name of a player for the log: "spotify" for
// org.mpris.MediaPlayer2.spotify.
func mpName(bus string) string { return strings.TrimPrefix(bus, "org.mpris.MediaPlayer2.") }

// MixPosition gives the balance position of a ChatMix position: the
// chat is the left side (or the right side with chatRight), and the
// game the other side. 100/100 is 0, the centre. A side at 30 % is a
// position of -70 for the left side, or 70 for the right side, as the
// balance panel reads them.
func MixPosition(m provider.ChatMix, chatRight bool) float64 {
	left, right := m.Chat, m.Game
	if chatRight {
		left, right = right, left
	}
	return float64(max(-100, min(100, left-right)))
}

// The names that the headset logic uses: the media module's topic, and
// the audio module's topic and actions.
//
// TODO(step 8): the headset module names them in its own code.
const (
	mediaTopic  = "media"
	audioTopic  = "audio"
	muteInput   = "audio.mute-input"
	unmuteInput = "audio.unmute-input"
)
