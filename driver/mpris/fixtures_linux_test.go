package mpris

import (
	"encoding/json"
	"os"
	"os/exec"
	"testing"

	"github.com/godbus/dbus/v5"
)

// fixture is a fake player. The recorder gives each to the real
// playerctl, and testdata/playerctl.json keeps what it printed.
type fixture struct {
	bus      string // the name after org.mpris.MediaPlayer2.
	status   string
	meta     map[string]dbus.Variant
	position any  // nil: no Position property
	hidden   bool // Position is not in GetAll, only in Get
	cantPlay bool // CanPlay is false
}

func fixtures() []fixture {
	v := dbus.MakeVariant
	return []fixture{
		{bus: "spotify", status: "Playing", position: int64(42000000), meta: map[string]dbus.Variant{
			"mpris:trackid": v(dbus.ObjectPath("/com/spotify/track/1")),
			"xesam:url":     v("https://open.spotify.com/track/1"),
			"xesam:title":   v("Song Title"),
			"xesam:artist":  v([]string{"Artist One", "Artist Two"}),
			"mpris:length":  v(uint64(215000000)),
			"mpris:artUrl":  v("https://i.scdn.co/image/ab67"),
		}},
		{bus: "firefox.instance_1_42", status: "Paused", position: int64(1000), hidden: true, meta: map[string]dbus.Variant{
			"xesam:url":    v("https://www.youtube.com/watch?v=abc"),
			"xesam:title":  v("Video — straße"),
			"xesam:artist": v([]string{"Channel"}),
			"mpris:length": v(int64(600000000)),
			"mpris:artUrl": v("file:///tmp/firefox-mpris/1.png"),
		}},
		{bus: "vlc", status: "Stopped", position: int64(0), meta: map[string]dbus.Variant{}},
		{bus: "mpv", status: "Playing", meta: map[string]dbus.Variant{
			"xesam:title":  v("x"),
			"xesam:artist": v("Solo"),
			"mpris:length": v(float64(1.5e8)),
		}},
		{bus: "chromium.instance123", status: "Playing", position: int64(-5), meta: map[string]dbus.Variant{
			"xesam:title":  v("Short"),
			"xesam:artist": v([]string{}),
			"mpris:length": v(int32(5000000)),
		}},
		{bus: "audacious", status: "Stopped", position: int64(5), meta: map[string]dbus.Variant{
			"xesam:title": v("Stopped song"),
		}},
		{bus: "elisa", status: "Playing", position: int64(5), meta: map[string]dbus.Variant{}},
		{bus: "clementine", status: "Paused", position: int64(5), meta: map[string]dbus.Variant{
			"mpris:trackid": v(dbus.ObjectPath("/org/mpris/MediaPlayer2/TrackList/NoTrack")),
		}},
		{bus: "kdeconnect.mpris_000001", status: "Playing", position: int64(7), cantPlay: true, meta: map[string]dbus.Variant{
			"xesam:title": v("Phone"),
		}},
		{bus: "rhythmbox", status: "Playing", position: uint64(99), meta: map[string]dbus.Variant{
			"xesam:title":  v("Tab\there"),
			"xesam:url":    v("file:///music/a%20b.mp3"),
			"mpris:length": v(int64(-1)),
		}},
	}
}

func (f fixture) props() *props {
	p := player(f.status, f.meta, f.position)
	if f.cantPlay {
		p.values[playerIface]["CanPlay"] = dbus.MakeVariant(false)
	}
	if f.hidden {
		p.noGetAll = map[string]bool{"Position": true}
	}
	return p
}

// recorded is what playerctl printed for a fixture.
type recorded struct {
	Bus    string
	Code   int
	Stdout string
}

const recordFile = "testdata/playerctl.json"

// TestRecordPlayerctl records testdata/playerctl.json with the real
// playerctl on a private bus. It runs only with TALLY_RECORD_PLAYERCTL=1.
func TestRecordPlayerctl(t *testing.T) {
	if os.Getenv("TALLY_RECORD_PLAYERCTL") != "1" {
		t.Skip("set TALLY_RECORD_PLAYERCTL=1 to record")
	}
	bin, err := exec.LookPath("playerctl")
	if err != nil {
		t.Fatal(err)
	}
	addr := privateBus(t)
	var out []recorded
	for _, f := range fixtures() {
		c := export(t, addr, busPrefix+f.bus, f.props())
		cmd := exec.Command(bin, "--player", f.bus, "metadata", "--format", playerctlFormat)
		cmd.Env = append(os.Environ(), "DBUS_SESSION_BUS_ADDRESS="+addr)
		stdout, err := cmd.Output()
		code := 0
		if e, ok := err.(*exec.ExitError); ok {
			code = e.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		if e, ok := err.(*exec.ExitError); ok {
			t.Logf("%s: %s", f.bus, e.Stderr)
		}
		out = append(out, recorded{Bus: f.bus, Code: code, Stdout: string(stdout)})
		c.Close()
	}
	b, _ := json.MarshalIndent(out, "", "  ")
	if err := os.WriteFile(recordFile, append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

// playerctlFormat is the playerctl format of the old "media" status:
// status, player, URL, title, artist, position (µs), length (µs), cover
// URL.
const playerctlFormat = "{{status}}\t{{playerName}}\t{{xesam:url}}\t{{title}}\t{{artist}}\t{{position}}\t{{mpris:length}}\t{{mpris:artUrl}}"
