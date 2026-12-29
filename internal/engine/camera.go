package engine

import (
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/internal/status"
)

// The camera key: the power of a camera behind a smart plug and the
// fade to black of its ATEM, on one key.
//
// The power status runs at the start and on its triggers (every 30 s by
// default). It runs again when the ATEM goes offline, and soon after a
// power command: at once, and again after each of powerPolls. When the
// ATEM connects, the power is on.
//
// While the power is off (or not known, with the ATEM offline), a tap
// turns it on at once, on key down. While it is on, a tap toggles the
// fade to black on the release, and a long press turns the power off.
// While the ATEM starts, a tap does nothing, and the waiting ring laps
// (see busy.go).
//
// A fade shows at once on the tap: the state "fading", with a ring in
// the colour of the target state. Until the ATEM tells that the fade
// runs, the ring laps once in fadeLap. Then it follows the frames of the
// fade: one lap is the whole fade. A fade that the ATEM's own button
// starts shows the same, with the direction from the state before. When
// no fade starts within fadeWait of the tap, the key warns.

// powerPolls are the times after a power command at which the power
// status runs again.
var powerPolls = []time.Duration{3 * time.Second, 10 * time.Second}

const (
	// fadeLap is the time of one lap of the ring before the fade starts.
	fadeLap = time.Second
	// fadeWait is the time after a tap in which the fade must start.
	fadeWait = time.Second
)

// fadeRun is a fade that the camera key shows.
type fadeRun struct {
	toBlack bool
	// started tells that the ATEM reports the fade.
	started bool
	// from is the start of the lap: the tap, or the start of the fade.
	from time.Time
	// p is the progress from the frames of the ATEM, when known.
	p     float64
	known bool
	tick  clock.Timer
	fail  clock.Timer
}

type cameraKey struct {
	e     *Engine
	i     int
	k     *config.CameraKey
	power status.Power
	fade  provider.FadeState
	ftb   provider.Fade
	// use tells if a program uses the camera.
	use    provider.CameraUse
	status reporter
	// ok tells that the last run of the power status worked.
	ok  bool
	src *binding
	w   warner
	// polls are the runs of the power status after a power command.
	polls   []clock.Timer
	pollGen int
	// fading is the fade that the key shows, or nil. fadeGen stops the
	// timers of an old fade.
	fading  *fadeRun
	fadeGen int
	// endStart ends the waiting ring of STARTING, or is nil.
	endStart func()
}

func newCameraKey(e *Engine, i int, k *config.CameraKey) *cameraKey {
	c := &cameraKey{e: e, i: i, k: k, fade: provider.FadeOffline}
	c.w = warner{e: e, redraw: c.draw}
	return c
}

// report takes the result of a run of the power status. It comes
// before the state of the same run.
func (c *cameraKey) report(r core.Result) {
	c.status.result(c.e.log, keyName(c.i)+" power status", r)
	c.ok = r.Code == 0
}

// took takes the output of the power status.
func (c *cameraKey) took(s state.State) {
	p := status.PowerUnknown
	if c.ok {
		p = status.ParsePower(core.TextOf(&s))
	}
	if p != c.power {
		c.power = p
		c.draw()
	}
}

// state gives the state of the key, as status.CameraState.
func (c *cameraKey) state() string { return status.CameraState(c.power, c.fade, c.use) }

func (c *cameraKey) draw() {
	c.followStart()
	if f := c.fading; f != nil && c.e.holdOf(c.i) == 0 {
		target := status.FadeTarget(f.toBlack, c.use)
		c.e.drawFace(c.i, status.CameraFading(c.k, target, c.progress()), c.w.on)
		return
	}
	c.e.drawFace(c.i, status.CameraFace(c.k, c.state(), c.use, c.e.holdOf(c.i)), c.w.on)
}

func (c *cameraKey) start() {
	e := c.e
	c.src = e.bindStatus(keyName(c.i), config.Status{Argv: c.k.Power.Status}, c.k.Power.Refresh,
		slotHook{state: c.took, report: c.report})
	if e.d.Fade == nil {
		return
	}
	c.ftb = e.d.Fade(c.k.Host)
	states := c.ftb.States()
	go func() {
		for s := range states {
			e.post(func() { c.fadeStatus(s) })
		}
	}()
}

// fadeStatus takes a new status of the ATEM. A connect tells that the
// power is on; a disconnect runs the power status, as the power may be
// off. The frames of a fade only change the progress: the ticks of the
// fade draw it, at most once in frameEvery.
func (c *cameraKey) fadeStatus(st provider.FadeStatus) {
	s, was := st.State, c.fade
	if s == provider.FadeTransition {
		if c.fading == nil {
			c.startFade(was != provider.FadeBlack, false)
		}
		f := c.fading
		if !f.started {
			f.started, f.from = true, c.e.d.Clock.Now()
			if f.fail != nil {
				f.fail.Stop()
				f.fail = nil
			}
		}
		f.p, f.known = st.Progress()
	} else if c.fading != nil && (c.fading.started || s != was) {
		c.stopFade()
	}
	if s == was {
		return
	}
	c.fade = s
	switch {
	case was == provider.FadeOffline:
		c.power = status.PowerOn
	case s == provider.FadeOffline:
		c.src.refresh(nil)
	}
	c.draw()
}

// camera takes the use of the camera.
func (c *cameraKey) camera(u provider.CameraUse) {
	if u == c.use {
		return
	}
	c.use = u
	c.draw()
}

// gestures: a long press only while the power is on.
func (c *cameraKey) gestures() (long, double bool) {
	switch c.state() {
	case "off", "unknown":
		return false, false
	}
	return true, false
}

// press is the tap.
func (c *cameraKey) press() {
	switch c.state() {
	case "off", "unknown":
		c.setPower(true)
	case "starting":
		c.e.log(keyName(c.i) + ": the ATEM " + c.k.Host + " starts; the tap does nothing")
	default:
		if c.fading != nil {
			c.e.log(keyName(c.i) + ": a fade runs; the tap does nothing")
			return
		}
		c.toggle()
	}
}

func (c *cameraKey) longPress() { c.setPower(false) }
func (c *cameraKey) doubleTap() {}

// toggle toggles the fade to black, as the ATEM key does.
func (c *cameraKey) toggle() {
	failed := func(msg string) {
		c.e.log(keyName(c.i) + ": " + msg)
		c.w.warn()
	}
	if c.ftb == nil {
		failed("atem " + c.k.Host + " is offline")
		return
	}
	c.startFade(c.fade != provider.FadeBlack, true)
	g := c.fadeGen
	f, ctx := c.ftb, c.e.ctx
	c.e.spawn(func() func() {
		if err := f.Toggle(ctx); err != nil {
			return func() {
				if g == c.fadeGen {
					c.stopFade()
				}
				failed(err.Error())
			}
		}
		return nil
	})
}

// startFade starts a fade. After a tap, it shows the fade at once, and
// the key warns when no fade starts within fadeWait.
func (c *cameraKey) startFade(toBlack, tap bool) {
	c.stopFade()
	f := &fadeRun{toBlack: toBlack, from: c.e.d.Clock.Now()}
	c.fading = f
	g := c.fadeGen
	var tick func()
	tick = func() {
		if g != c.fadeGen {
			return
		}
		c.draw()
		f.tick = c.e.after(frameEvery, tick)
	}
	f.tick = c.e.after(frameEvery, tick)
	if tap {
		f.fail = c.e.after(fadeWait, func() {
			if g != c.fadeGen {
				return
			}
			c.e.log(keyName(c.i) + ": the ATEM " + c.k.Host + " did not start a fade")
			c.stopFade()
			c.w.warn()
		})
		c.draw() // else the caller draws
	}
}

// progress gives the ring of the fade: the frames of the ATEM when
// known, else the lap.
func (c *cameraKey) progress() float64 {
	f := c.fading
	if f.started && f.known {
		return f.p
	}
	lap := c.e.d.Clock.Now().Sub(f.from) % fadeLap
	return float64(lap) / float64(fadeLap)
}

// followStart laps the waiting ring while the key is STARTING: the
// power is on, and the ATEM is not connected yet.
func (c *cameraKey) followStart() {
	starting := c.state() == "starting"
	switch {
	case starting && c.endStart == nil:
		c.endStart = c.e.beginBusy(c.i, 0)
	case !starting && c.endStart != nil:
		c.endStart()
		c.endStart = nil
	}
}

// stopFade stops the fade that the key shows. The caller draws.
func (c *cameraKey) stopFade() {
	c.fadeGen++
	if f := c.fading; f != nil {
		for _, t := range []clock.Timer{f.tick, f.fail} {
			if t != nil {
				t.Stop()
			}
		}
	}
	c.fading = nil
}

// setPower runs the power command. After a success, the key shows the
// new power at once. Then the power status runs soon, to confirm it.
func (c *cameraKey) setPower(on bool) {
	argv, word, p := c.k.Power.Off, "off", status.PowerOff
	if on {
		argv, word, p = c.k.Power.On, "on", status.PowerOn
	}
	c.e.log(keyName(c.i) + ": camera power " + word + ": " + core.Show(argv))
	c.e.run(argv, func(r core.Result) {
		if r.Code != 0 {
			c.e.log(failure(keyName(c.i)+" power "+word, r))
			c.w.warn()
		} else if c.power != p {
			c.power = p
			c.draw()
		}
		c.poll()
	})
}

// poll runs the power status now, and again after each of powerPolls.
func (c *cameraKey) poll() {
	c.stopPolls()
	c.src.refresh(nil)
	g := c.pollGen
	for _, d := range powerPolls {
		c.polls = append(c.polls, c.e.after(d, func() {
			if g == c.pollGen {
				c.src.refresh(nil)
			}
		}))
	}
}

func (c *cameraKey) stopPolls() {
	c.pollGen++
	for _, t := range c.polls {
		t.Stop()
	}
	c.polls = nil
}

func (c *cameraKey) stop() {
	c.w.stop()
	c.stopPolls()
	c.stopFade()
	c.endStart = nil // stopControls takes the rings away
	if c.ftb != nil {
		_ = c.ftb.Close()
	}
}

// Camera tells the engine the use of the camera whose V4L2 name holds
// device. It never blocks and is safe from any goroutine.
func (e *Engine) Camera(device string, u provider.CameraUse) {
	e.post(func() {
		for _, k := range e.keys {
			if c, ok := k.(*cameraKey); ok && c.k.Device == device {
				c.camera(u)
			}
		}
	})
}

func (c *cameraKey) refreshStatus() { c.src.refresh(nil) }
func (c *cameraKey) warnNow()       { c.w.warn() }
