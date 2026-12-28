package engine

import (
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/provider"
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
// While the ATEM starts, a tap does nothing.

// powerPolls are the times after a power command at which the power
// status runs again.
var powerPolls = []time.Duration{3 * time.Second, 10 * time.Second}

type cameraKey struct {
	e     *Engine
	i     int
	k     *config.CameraKey
	power status.Power
	fade  provider.FadeState
	ftb   provider.Fade
	// use tells if a program uses the camera.
	use     provider.CameraUse
	status  reporter
	refresh *serial
	w       warner
	// polls are the runs of the power status after a power command.
	polls   []clock.Timer
	pollGen int
}

func newCameraKey(e *Engine, i int, k *config.CameraKey) *cameraKey {
	c := &cameraKey{e: e, i: i, k: k, fade: provider.FadeOffline}
	c.w = warner{e: e, redraw: c.draw}
	c.refresh = newSerial(func(done func()) {
		e.run(k.Power.Status, func(r provider.Result) {
			c.status.result(e.log, keyName(i)+" power status", k.Power.Status, r)
			p := status.PowerUnknown
			if r.Code == 0 {
				p = status.ParsePower(r.Stdout)
			}
			if p != c.power {
				c.power = p
				c.draw()
			}
			done()
		})
	})
	return c
}

// state gives the state of the key, as status.CameraState.
func (c *cameraKey) state() string { return status.CameraState(c.power, c.fade, c.use) }

func (c *cameraKey) draw() {
	c.e.drawFace(c.i, status.CameraFace(c.k, c.state(), c.use, c.e.holdOf(c.i)), c.w.on)
}

func (c *cameraKey) start() {
	e := c.e
	c.refresh.run(nil)
	if e.d.Triggers != nil {
		for _, t := range c.k.Power.Refresh {
			e.d.Triggers.On(t, func() { e.post(func() { c.refresh.run(nil) }) })
		}
	}
	if e.d.Fade == nil {
		return
	}
	c.ftb = e.d.Fade(c.k.Host)
	states := c.ftb.States()
	go func() {
		for s := range states {
			e.post(func() { c.fadeState(s) })
		}
	}()
}

// fadeState takes a new state of the ATEM. A connect tells that the
// power is on; a disconnect runs the power status, as the power may be
// off.
func (c *cameraKey) fadeState(s provider.FadeState) {
	was := c.fade
	if s == was {
		return
	}
	c.fade = s
	switch {
	case was == provider.FadeOffline:
		c.power = status.PowerOn
	case s == provider.FadeOffline:
		c.refresh.run(nil)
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
	f, ctx := c.ftb, c.e.ctx
	c.e.spawn(func() func() {
		if err := f.Toggle(ctx); err != nil {
			return func() { failed(err.Error()) }
		}
		return nil
	})
}

// setPower runs the power command. After a success, the key shows the
// new power at once. Then the power status runs soon, to confirm it.
func (c *cameraKey) setPower(on bool) {
	argv, word, p := c.k.Power.Off, "off", status.PowerOff
	if on {
		argv, word, p = c.k.Power.On, "on", status.PowerOn
	}
	c.e.log(keyName(c.i) + ": camera power " + word + ": " + provider.Show(argv))
	c.e.run(argv, func(r provider.Result) {
		if r.Code != 0 {
			c.e.log(failure(keyName(c.i)+" power "+word, argv, r))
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
	c.refresh.run(nil)
	g := c.pollGen
	for _, d := range powerPolls {
		c.polls = append(c.polls, c.e.after(d, func() {
			if g == c.pollGen {
				c.refresh.run(nil)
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
