package engine

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/modules/atem"
	"github.com/danielbodart/tally/internal/modules/camera"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// cameraKey is the camera key of Dan's desk: a generic key on the camera
// and atem modules, with the faces of each state.
const cameraKey = `{"id": "cam", "label": "Camera", "icon": "camera", "status": {"source": "camera", "args": ["cam"]},
	"press": {"action": "camera.toggle", "args": ["cam"]}, "longPress": {"action": "camera.power", "args": ["cam", "off"]},
	"states": {"off": {"sub": "Off", "tone": "dim"}, "unknown": {"sub": "Unknown", "tone": "dim"},
		"ready": {"sub": "Ready", "tone": "on"}, "live": {"sub": "Live", "tone": "active"},
		"ftb": {"icon": "camera-off", "sub": "FTB", "tone": "alert", "blink": true}, "fading": {"sub": "Fading", "tone": "idle"}}}`

// cameraSections are the atem and camera sections of the camera key.
const cameraSections = `"atem": {"switchers": {"studio": {"host": "10.0.0.227"}}},
	"camera": {"cam": {"atem": "studio", "device": "ATEM Mini Pro",
		"power": {"on": ["studio", "on"], "off": ["studio", "off"], "status": ["studio", "status"]}}}`

const cameraConfig = `{"keys": [` + cameraKey + `], ` + cameraSections + `}`

// plug is the fake smart plug.
type plug struct {
	mu   sync.Mutex
	on   bool
	fail bool
}

func (p *plug) answers() map[string]func([]string) command.Output {
	set := func(on bool) func([]string) command.Output {
		return func([]string) command.Output {
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.fail {
				return command.Output{Code: 1, Stderr: "no answer"}
			}
			p.on = on
			return command.Output{}
		}
	}
	return map[string]func([]string) command.Output{
		"studio on":  set(true),
		"studio off": set(false),
		"studio status": func([]string) command.Output {
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.fail {
				return command.Output{Code: 1}
			}
			if p.on {
				return command.Output{Stdout: "on\n"}
			}
			return command.Output{Stdout: "off\n"}
		},
	}
}

func newCameraRig(t *testing.T, on bool) (*rig, *plug) {
	t.Helper()
	p := &plug{on: on}
	g := newRig(t, cameraConfig, p.answers())
	g.e.Start()
	g.settle()
	return g, p
}

// fadeTo moves the fake ATEM and waits for the key to show it.
func (g *rig) fadeTo(t *testing.T, s atem.FadeState, sub string) {
	t.Helper()
	g.fade.set(s)
	g.waitFor(t, "the key shows "+sub, func() bool { return g.face(0).Sub == sub })
}

// commands gives the power commands that ran, without the status runs.
func (g *rig) commands() []string {
	var out []string
	for _, c := range g.r.took() {
		if c != "studio status" {
			out = append(out, c)
		}
	}
	return out
}

func TestCameraKeyFaces(t *testing.T) {
	g, _ := newCameraRig(t, false)
	if f := g.face(0); f.Sub != "Off" || f.Tone != "dim" || f.Label != "Camera" || f.Icon != config.BuiltinIcon("camera") {
		t.Errorf("off %+v", f)
	}
	g, _ = newCameraRig(t, true)
	if f := g.face(0); f.Sub != view.RunningWord || f.Tone != theme.RunningTone {
		t.Errorf("starting %+v", f)
	}
	g.fadeTo(t, atem.Live, "Ready")
	if f := g.face(0); f.Tone != "on" {
		t.Errorf("ready %+v", f)
	}
	g.uses.Set("ATEM Mini Pro", camera.Use{On: true, App: "zoom"})
	g.settle()
	if f := g.face(0); f.Sub != "zoom" || f.SubFallback != "Live" || f.Tone != "active" {
		t.Errorf("live %+v", f)
	}
	// Another camera does not change the key.
	g.uses.Set("Logitech", camera.Use{})
	g.settle()
	if f := g.face(0); f.Sub != "zoom" {
		t.Errorf("another camera changed the key: %+v", f)
	}
	g.fadeTo(t, atem.Black, "FTB")
	if f := g.face(0); f.Tone != "alert" || !f.Blink || f.Icon != config.BuiltinIcon("camera-off") {
		t.Errorf("ftb %+v", f)
	}
	g.fadeTo(t, atem.Transition, "Fading")
	g.uses.Set("ATEM Mini Pro", camera.Use{On: true})
	g.fadeTo(t, atem.Live, "Live")
	if f := g.face(0); f.SubFallback != "" {
		t.Errorf("live with no name %+v", f)
	}
}

// Power off: a tap turns the power on, at once on key down. The key
// shows RUNNING until the ATEM connects.
func TestCameraTapPowersOn(t *testing.T) {
	g, p := newCameraRig(t, false)
	g.keyDown(0)
	if got := g.commands(); !slices.Equal(got, []string{"studio on"}) {
		t.Fatalf("ran %q", got)
	}
	if f := g.face(0); f.Sub != view.RunningWord || !p.on {
		t.Errorf("after the tap %+v", f)
	}
	g.keyUp(0)
	// The status runs again soon after the command.
	before := g.calls("studio status")
	g.advance(3 * time.Second)
	g.advance(7 * time.Second)
	if n := g.calls("studio status"); n != before+2 {
		t.Errorf("the status ran %d more times, want 2", n-before)
	}
	g.fadeTo(t, atem.Live, "Ready")
	if got := g.commands(); !slices.Equal(got, []string{"studio on"}) {
		t.Errorf("ran %q", got)
	}
}

// Power on: a tap toggles the fade to black on the release; a hold of
// 500 ms turns the power off, and its release does nothing.
func TestCameraTapFadesAndHoldPowersOff(t *testing.T) {
	g, p := newCameraRig(t, true)
	g.fadeTo(t, atem.Live, "Ready")
	g.keyDown(0)
	g.advance(ms(100))
	if f := g.face(0); f.Sub != "Ready" {
		t.Fatalf("key down acted: %+v", f)
	}
	g.keyUp(0)
	g.waitFor(t, "FTB", func() bool { return g.face(0).Sub == "FTB" })
	g.keyDown(0)
	g.keyUp(0)
	g.waitFor(t, "back to ready", func() bool { return g.face(0).Sub == "Ready" })

	// The hold: HOLD, OFF?, then OFF with the crossed-out camera.
	g.keyDown(0)
	g.advance(ms(290))
	f := g.face(0)
	if f.Sub != "Hold" || f.Badge != view.BadgePower || f.Hold <= 0 || f.Hold >= 0.5 {
		t.Errorf("at 290 ms %+v", f)
	}
	g.advance(ms(120))
	if f := g.face(0); f.Sub != "Off?" || f.Hold < 0.5 {
		t.Errorf("at 410 ms %+v", f)
	}
	g.advance(ms(90))
	if got := g.commands(); !slices.Equal(got, []string{"studio off"}) {
		t.Fatalf("ran %q", got)
	}
	if f := g.face(0); f.Sub != "Off" || f.Hold != 1 || f.Icon == nil || *f.Icon != *config.BuiltinIcon("camera-off") || p.on {
		t.Errorf("at 500 ms %+v", f)
	}
	g.keyUp(0)
	if f := g.face(0); f.Sub != "Off" || f.Hold != 0 || f.Badge != view.BadgeNone || f.Tone != "dim" {
		t.Errorf("after the release %+v", f)
	}
	if got := g.commands(); !slices.Equal(got, []string{"studio off"}) {
		t.Errorf("the release acted: %q", got)
	}
	// The power status wins over the ATEM, which goes some time later.
	g.fade.set(atem.Offline)
	g.waitFor(t, "status after offline", func() bool { return g.face(0).Sub == "Off" })
}

// While the ATEM starts, a tap does nothing, and a hold turns the power
// off.
func TestCameraWhileStarting(t *testing.T) {
	g, _ := newCameraRig(t, true)
	g.keyDown(0)
	g.keyUp(0)
	if got := g.commands(); len(got) != 0 {
		t.Errorf("a tap while starting ran %q", got)
	}
	g.keyDown(0)
	g.advance(ms(500))
	g.keyUp(0)
	if got := g.commands(); !slices.Equal(got, []string{"studio off"}) {
		t.Errorf("ran %q", got)
	}
}

// A hold while the power is off shows no hold and does nothing more:
// the tap powers on, and the key shows RUNNING with its ring.
func TestCameraHoldWhileOff(t *testing.T) {
	g, _ := newCameraRig(t, false)
	g.keyDown(0)
	g.advance(ms(600))
	if f := g.face(0); f.Sub != view.RunningWord || f.Badge != view.BadgeNone || !near(f.Hold, 0.6) {
		t.Errorf("hold while off: %+v", f)
	}
	g.keyUp(0)
	if got := g.commands(); !slices.Equal(got, []string{"studio on"}) {
		t.Errorf("ran %q", got)
	}
}

// A failed power command shows FAILED and keeps the state.
func TestCameraPowerFailure(t *testing.T) {
	g, p := newCameraRig(t, false)
	p.mu.Lock()
	p.fail = true
	p.mu.Unlock()
	g.keyDown(0)
	if f := g.face(0); !f.Warn {
		t.Errorf("no warning %+v", f)
	}
	g.advance(WarnFor * time.Millisecond)
	// The status failed too: the power is not known.
	if f := g.face(0); f.Warn || f.Sub != "Unknown" {
		t.Errorf("after the warning %+v", f)
	}
}

// A connect of the ATEM tells that the power is on; a disconnect runs the
// power status.
func TestCameraFollowsTheATEM(t *testing.T) {
	g, p := newCameraRig(t, false)
	// Someone turned the power on elsewhere: the status says off until
	// its next run, but the ATEM connects.
	p.mu.Lock()
	p.on = true
	p.mu.Unlock()
	g.fadeTo(t, atem.Live, "Ready")
	p.mu.Lock()
	p.on = false
	p.mu.Unlock()
	before := g.calls("studio status")
	g.fade.set(atem.Offline)
	g.waitFor(t, "off", func() bool { return g.face(0).Sub == "Off" })
	if g.calls("studio status") != before+1 {
		t.Error("the disconnect did not run the status")
	}
}

// The states of the config are the faces: here OFF is DARK on idle, and
// FTB does not blink.
func TestCameraStatesFromTheConfig(t *testing.T) {
	g := newRig(t, `{"keys": [{"id": "cam", "label": "Cam", "icon": "fade-to-black", "status": {"source": "camera", "args": ["cam"]},
		"states": {"off": {"sub": "Dark", "tone": "idle"}, "ftb": {"sub": "Black", "tone": "alert"}}}], `+cameraSections+`}`, (&plug{}).answers())
	g.e.Start()
	g.settle()
	if f := g.face(0); f.Sub != "Dark" || f.Tone != "idle" || f.Label != "Cam" || f.Icon != config.BuiltinIcon("fade-to-black") {
		t.Errorf("off %+v", f)
	}
	g.fadeTo(t, atem.Black, "Black")
	if f := g.face(0); f.Blink {
		t.Errorf("ftb blinks: %+v", f)
	}
}

// The overlays of one key apply in the order of the wiring: the camera
// first, then the audio module. So the NO MIC of a missing input goes on
// top of the camera's hold face.
func TestCameraAndAudioOverlaysCompose(t *testing.T) {
	p := &plug{on: true}
	a := &audio{}
	g := newRig(t, `{"keys": [`+cameraKey+`], `+cameraSections+`, "audio": {"needs": {"cam": {"vmic": "raw"}}}}`,
		p.answers(), func(d *rigSetup) { d.Audio = a })
	g.e.Start()
	g.settle()
	g.fadeTo(t, atem.Live, "Ready")
	g.inputs("vmic", "vmic")
	if f := g.face(0); f.Sub != "No mic" || f.Tone != "dim" {
		t.Fatalf("missing: %+v", f)
	}
	g.keyDown(0)
	g.advance(ms(290))
	if f := g.face(0); f.Sub != "No mic" || f.Badge != view.BadgePower || f.Hold <= 0 {
		t.Errorf("hold: %+v", f)
	}
	// The release before 500 ms is a tap: it fades to black.
	g.keyUp(0)
	g.inputs("vmic", "vmic", "raw")
	g.waitFor(t, "FTB", func() bool { return g.face(0).Sub == "FTB" })
}

// A power status that fails and an ATEM that is offline: the key shows
// UNKNOWN from the start, and a hold of 500 ms does nothing.
func TestCameraUnknownAtTheStart(t *testing.T) {
	p := &plug{fail: true}
	g := newRig(t, cameraConfig, p.answers())
	g.e.Start()
	g.settle()
	if f := g.face(0); f.Sub != "Unknown" || f.Tone != "dim" {
		t.Errorf("start %+v", f)
	}
	g.keyDown(0)
	g.advance(ms(600))
	g.keyUp(0)
	if got := g.commands(); !slices.Equal(got, []string{"studio on"}) {
		t.Errorf("ran %q", got)
	}
}
