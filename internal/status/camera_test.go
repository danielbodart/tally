package status

import (
	"testing"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/internal/view"
)

func TestPowerOf(t *testing.T) {
	for in, want := range map[string]Power{
		"on": PowerOn, "ON": PowerOn, "off": PowerOff, "Off now": PowerUnknown,
		"": PowerUnknown, "maybe": PowerUnknown, "online": PowerUnknown,
	} {
		if got := PowerOf(state.New(in)); got != want {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
}

func TestCameraState(t *testing.T) {
	use := provider.CameraUse{On: true, App: "zoom"}
	for _, c := range []struct {
		p    Power
		f    provider.FadeState
		use  provider.CameraUse
		want string
	}{
		{PowerOff, provider.FadeOffline, provider.CameraUse{}, "off"},
		{PowerOff, provider.FadeLive, use, "off"},
		{PowerUnknown, provider.FadeOffline, provider.CameraUse{}, "unknown"},
		{PowerOn, provider.FadeOffline, use, "starting"},
		{PowerOn, provider.FadeLive, provider.CameraUse{}, "ready"},
		{PowerUnknown, provider.FadeLive, provider.CameraUse{}, "ready"},
		{PowerOn, provider.FadeLive, use, "live"},
		{PowerOn, provider.FadeBlack, use, "ftb"},
		{PowerOn, provider.FadeTransition, provider.CameraUse{}, "ftb"},
	} {
		if got := CameraState(c.p, c.f, c.use); got != c.want {
			t.Errorf("%v %v %v: %q, want %q", c.p, c.f, c.use, got, c.want)
		}
	}
}

func TestCameraFace(t *testing.T) {
	k := &config.CameraKey{}
	cam, off := config.BuiltinIcon("camera"), config.BuiltinIcon("camera-off")
	for _, c := range []struct {
		state string
		want  view.Face
	}{
		{"off", view.Face{Icon: cam, Label: "Camera", Sub: "Off", Tone: "dim"}},
		{"unknown", view.Face{Icon: cam, Label: "Camera", Sub: "Unknown", Tone: "dim"}},
		{"starting", view.Face{Icon: cam, Label: "Camera", Sub: "Starting", Tone: "idle", RingTone: "on"}},
		{"ready", view.Face{Icon: cam, Label: "Camera", Sub: "Ready", Tone: "on"}},
		{"live", view.Face{Icon: cam, Label: "Camera", Sub: "Live", Tone: "active"}},
		{"ftb", view.Face{Icon: off, Label: "Camera", Sub: "FTB", Tone: "alert", Blink: true}},
	} {
		if got := CameraFace(k, c.state, provider.CameraUse{}, 0); got != c.want {
			t.Errorf("%s:\n got  %+v\n want %+v", c.state, got, c.want)
		}
	}
	// The program's name, with the state word as the fallback.
	if f := CameraFace(k, "live", provider.CameraUse{On: true, App: " zoom "}, 0); f.Sub != "zoom" || f.SubFallback != "Live" {
		t.Errorf("live %+v", f)
	}
	// The hold: HOLD, OFF?, OFF with the crossed-out camera.
	for _, c := range []struct {
		hold float64
		sub  string
	}{{0.3, "Hold"}, {0.5, "Off?"}, {0.99, "Off?"}, {1, "Off"}} {
		f := CameraFace(k, "ready", provider.CameraUse{}, c.hold)
		if f.Sub != c.sub || f.Hold != c.hold || f.Badge != view.BadgePower || f.Tone != "on" {
			t.Errorf("hold %v: %+v", c.hold, f)
		}
		if (f.Icon == off) != (c.hold >= 1) {
			t.Errorf("hold %v: icon %+v", c.hold, f.Icon)
		}
	}
	if f := CameraFace(k, "live", provider.CameraUse{On: true, App: "zoom"}, 0.3); f.Sub != "Hold" || f.SubFallback != "" {
		t.Errorf("hold on live %+v", f)
	}
}

func TestHeadsetHints(t *testing.T) {
	base := view.Face{Icon: config.BuiltinIcon("headset"), Label: "Headset", Sub: "Active", Tone: "active",
		Badge: view.BadgeBattery, Battery: view.Battery{Percent: 66}, Blink: true}
	want := view.Face{Icon: config.BuiltinIcon("headset-off"), Label: "Headset", Tone: "active", Battery: view.Battery{Percent: 66},
		Warn: true, Reason: "Headset off"}
	if f := HeadsetOff(base); f != want {
		t.Errorf("off %+v", f)
	}
	want.Icon, want.Reason, want.Badge = config.BuiltinIcon("headset"), "Bluetooth", view.BadgeBluetooth
	if f := BluetoothMode(base); f != want {
		t.Errorf("bluetooth %+v", f)
	}
	want.Reason, want.Badge = "Press on headset", view.BadgeNone
	if f := PressOnHeadset(base); f != want {
		t.Errorf("press on headset %+v", f)
	}
}

func TestCameraFading(t *testing.T) {
	k := &config.CameraKey{}
	for _, c := range []struct {
		target, ring, icon string
	}{{"ftb", "alert", "camera-off"}, {"ready", "on", "camera"}, {"live", "active", "camera"}} {
		f := CameraFading(k, c.target, 0.3)
		want := view.Face{Icon: config.BuiltinIcon(c.icon), Label: "Camera", Sub: "Fading", Tone: "idle", Hold: 0.3, RingTone: c.ring}
		if f != want {
			t.Errorf("%s: %+v, want %+v", c.target, f, want)
		}
	}
	if f := CameraFading(k, "ftb", 0); f.Hold != minRing {
		t.Errorf("the start has no ring: %+v", f)
	}
	for _, c := range []struct {
		toBlack bool
		use     provider.CameraUse
		want    string
	}{{true, provider.CameraUse{On: true}, "ftb"}, {false, provider.CameraUse{}, "ready"}, {false, provider.CameraUse{On: true}, "live"}} {
		if got := FadeTarget(c.toBlack, c.use); got != c.want {
			t.Errorf("FadeTarget(%v, %+v) = %q", c.toBlack, c.use, got)
		}
	}
}
