package transcript

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/tally/internal/modules/atem"
	"github.com/danielbodart/tally/internal/modules/audio"
	"github.com/danielbodart/tally/internal/modules/camera"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/modules/media"
	"github.com/danielbodart/tally/internal/provider"
)

var update = flag.Bool("update", false, "write the golden files of the transcript tests again")

// desk is Dan's real desk config.
var desk = filepath.Join("..", "..", "examples", "desk.json")

// dir holds the scripts and their golden files.
var dir = filepath.Join("..", "..", "testdata", "transcript")

func TestTranscript(t *testing.T) {
	scripts, err := filepath.Glob(filepath.Join(dir, "*.script"))
	if err != nil {
		t.Fatal(err)
	}
	if len(scripts) == 0 {
		t.Fatal("no scripts in " + dir)
	}
	for _, path := range scripts {
		name := strings.TrimSuffix(filepath.Base(path), ".script")
		t.Run(name, func(t *testing.T) {
			text, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			got := run(t, string(text))
			golden := strings.TrimSuffix(path, ".script") + ".golden"
			if *update {
				if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("%v (write it with -update)", err)
			}
			if got != string(want) {
				t.Errorf("the transcript of %s is not the golden file.\n%s", name, diff(string(want), got))
			}
		})
	}
}

// run runs a script on a new rig and gives the transcript: each step
// as "> step", and then its lines, indented. Comments and empty lines
// stay as they are.
//
// "include <file>" runs the steps of another file in dir, in place. Its
// steps show in the transcript too.
func run(t *testing.T, script string) string {
	g := newRig(t, desk)
	var b strings.Builder
	steps(t, g, &b, "script", script)
	return b.String()
}

func steps(t *testing.T, g *rig, b *strings.Builder, name, text string) {
	for n, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		s := strings.TrimSpace(line)
		if s == "" || strings.HasPrefix(s, "#") {
			b.WriteString(line + "\n")
			continue
		}
		if file, ok := strings.CutPrefix(s, "include "); ok {
			inc, err := os.ReadFile(filepath.Join(dir, file))
			if err != nil {
				t.Fatalf("%s line %d: %v", name, n+1, err)
			}
			b.WriteString("# include " + file + "\n")
			steps(t, g, b, file, string(inc))
			continue
		}
		if err := step(g, s); err != nil {
			t.Fatalf("%s line %d: %s: %v", name, n+1, s, err)
		}
		b.WriteString("> " + s + "\n")
		for _, l := range g.take() {
			b.WriteString("  " + l + "\n")
		}
	}
}

// step does one step of a script. The steps:
//
//	start
//	answer <argv as core.Show gives it> = "<stdout>"
//	answer <argv> = exit <code> "<stderr>"
//	press key <n>                 key down and key up at once
//	key down <n> | key up <n>
//	press dial <n>                dial down and dial up at once
//	turn dial <n> <ticks>         negative is left
//	tap strip <n>
//	fire audio | fire player
//	advance <duration>            as time.ParseDuration reads it
//	headset absent
//	headset [connected] [battery=<n>] [charge=battery|charging|plugged]
//	        [mic=live|muted] [mode=dongle|bluetooth] [mix=<game>/<chat>]
//	recording off | recording on ["<app>"]
//	inputs unknown | inputs default=<name> <name>...
//	camera "<device>" off | camera "<device>" on ["<app>"]
//	fade <host> offline|live|black | fade <host> transition <remaining>/<rate>
//	fade <host> fails "<message>" | fade <host> works
//	media none
//	media status=<s> [player=<p>] [url=<u>] [title=<t>] [artist=<a>]
//	      [position=<us>] [length=<us>] [art=<url>]
//	player none | player <bus> Playing|Paused|Stopped
//	display off | display on
func step(g *rig, s string) error {
	if rest, ok := strings.CutPrefix(s, "answer "); ok {
		return answer(g, rest)
	}
	w, err := words(s)
	if err != nil {
		return err
	}
	arg := func(i int) string {
		if i < len(w) {
			return w[i]
		}
		return ""
	}
	n := func(i int) (int, error) { return strconv.Atoi(arg(i)) }
	one := func(f func(int)) error {
		i, err := n(2)
		if err == nil {
			f(i)
		}
		return err
	}
	switch arg(0) + " " + arg(1) {
	case "press key":
		return one(func(i int) { g.keyDown(i); g.keyUp(i) })
	case "key down":
		return one(g.keyDown)
	case "key up":
		return one(g.keyUp)
	case "press dial":
		return one(func(i int) { g.dialDown(i); g.dialUp(i) })
	case "turn dial":
		i, err := n(2)
		if err != nil {
			return err
		}
		k, err := n(3)
		if err != nil {
			return err
		}
		g.dialTurn(i, k)
		return nil
	case "tap strip":
		return one(g.stripTap)
	case "fire audio":
		g.fireAudio()
		return nil
	case "fire player":
		g.firePlayer()
		return nil
	case "display off":
		g.display(true)
		return nil
	case "display on":
		g.display(false)
		return nil
	case "player none":
		g.setPlayer("", "")
		return nil
	case "media none":
		g.setMedia(media.Track{}, false)
		return nil
	case "recording off":
		g.recording(audio.Recording{})
		return nil
	case "recording on":
		g.recording(audio.Recording{On: true, App: arg(2)})
		return nil
	case "inputs unknown":
		g.inputs(audio.Inputs{})
		return nil
	case "headset absent":
		g.headset(provider.HeadsetState{})
		return nil
	}
	switch arg(0) {
	case "start":
		g.start()
	case "advance":
		d, err := time.ParseDuration(arg(1))
		if err != nil {
			return err
		}
		g.advance(d)
	case "headset":
		h, err := headset(w[1:])
		if err != nil {
			return err
		}
		g.headset(h)
	case "inputs":
		def, ok := strings.CutPrefix(arg(1), "default=")
		if !ok {
			return fmt.Errorf("want default=<name>")
		}
		g.inputs(audio.Inputs{Known: true, Default: def, Names: w[2:]})
	case "camera":
		switch arg(2) {
		case "off":
			g.camera(arg(1), camera.Use{})
		case "on":
			g.camera(arg(1), camera.Use{On: true, App: arg(3)})
		default:
			return fmt.Errorf("want on or off")
		}
	case "fade":
		return fade(g, arg(1), w[2:])
	case "media":
		m, err := mediaTrack(w[1:])
		if err != nil {
			return err
		}
		g.setMedia(m, true)
	case "player":
		g.setPlayer(arg(1), arg(2))
	default:
		return fmt.Errorf("unknown step")
	}
	return nil
}

func answer(g *rig, s string) error {
	cmd, res, ok := strings.Cut(s, " = ")
	if !ok {
		return fmt.Errorf("want <argv> = <result>")
	}
	w, err := words(res)
	if err != nil {
		return err
	}
	switch {
	case len(w) == 1:
		g.answer(cmd, command.Output{Stdout: w[0]})
	case len(w) == 3 && w[0] == "exit":
		code, err := strconv.Atoi(w[1])
		if err != nil {
			return err
		}
		g.answer(cmd, command.Output{Code: code, Stderr: w[2]})
	default:
		return fmt.Errorf(`want "<stdout>" or exit <code> "<stderr>"`)
	}
	return nil
}

func headset(w []string) (provider.HeadsetState, error) {
	h := provider.HeadsetState{Present: true, Battery: -1}
	for _, f := range w {
		k, v, _ := strings.Cut(f, "=")
		switch k {
		case "connected":
			h.Connected = true
		case "battery":
			n, err := strconv.Atoi(v)
			if err != nil {
				return h, err
			}
			h.Battery = n
		case "charge":
			switch v {
			case "battery":
				h.Charge = provider.ChargeBattery
			case "charging":
				h.Charge = provider.ChargeCharging
			case "plugged":
				h.Charge = provider.ChargePlugged
			default:
				return h, fmt.Errorf("unknown charge %q", v)
			}
		case "mic":
			switch v {
			case "live":
				h.Mic = provider.MicLive
			case "muted":
				h.Mic = provider.MicMuted
			default:
				return h, fmt.Errorf("unknown mic %q", v)
			}
		case "mode":
			h.ModeKnown = true
			switch v {
			case "dongle":
			case "bluetooth":
				h.Bluetooth = true
			default:
				return h, fmt.Errorf("unknown mode %q", v)
			}
		case "mix":
			game, chat, ok := strings.Cut(v, "/")
			gn, err1 := strconv.Atoi(game)
			cn, err2 := strconv.Atoi(chat)
			if !ok || err1 != nil || err2 != nil {
				return h, fmt.Errorf("want mix=<game>/<chat>")
			}
			h.Mix = provider.ChatMix{Known: true, Game: gn, Chat: cn}
		default:
			return h, fmt.Errorf("unknown headset field %q", f)
		}
	}
	return h, nil
}

func fade(g *rig, host string, w []string) error {
	if len(w) == 0 {
		return fmt.Errorf("want a state")
	}
	switch w[0] {
	case "offline", "live", "black":
		g.setFade(host, atem.Status{State: atem.FadeState(w[0])})
	case "transition":
		var s atem.Status
		s.State = atem.Transition
		if len(w) > 1 {
			r, rate, ok := strings.Cut(w[1], "/")
			var err1, err2 error
			s.Remaining, err1 = strconv.Atoi(r)
			s.Rate, err2 = strconv.Atoi(rate)
			if !ok || err1 != nil || err2 != nil {
				return fmt.Errorf("want <remaining>/<rate>")
			}
		}
		g.setFade(host, s)
	case "fails":
		if len(w) != 2 {
			return fmt.Errorf(`want fails "<message>"`)
		}
		g.failFade(host, w[1])
	case "works":
		g.failFade(host, "")
	default:
		return fmt.Errorf("unknown fade %q", w[0])
	}
	return nil
}

func mediaTrack(w []string) (media.Track, error) {
	m := media.Track{Position: -1, Length: -1}
	for _, f := range w {
		k, v, ok := strings.Cut(f, "=")
		if !ok {
			return m, fmt.Errorf("want <field>=<value>, not %q", f)
		}
		var err error
		switch k {
		case "status":
			m.Status = v
		case "player":
			m.Player = v
		case "url":
			m.URL = v
		case "title":
			m.Title = v
		case "artist":
			m.Artist = v
		case "art":
			m.ArtURL = v
		case "position":
			m.Position, err = strconv.ParseInt(v, 10, 64)
		case "length":
			m.Length, err = strconv.ParseInt(v, 10, 64)
		default:
			return m, fmt.Errorf("unknown media field %q", k)
		}
		if err != nil {
			return m, err
		}
	}
	return m, nil
}

// words splits a step on spaces. A Go string in double quotes, also in
// a word as title="A B", is one part of a word, without its quotes.
func words(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	in := false
	for len(s) > 0 {
		switch c := s[0]; {
		case c == ' ':
			if in {
				out = append(out, cur.String())
				cur.Reset()
				in = false
			}
			s = s[1:]
		case c == '"':
			q, err := strconv.QuotedPrefix(s)
			if err != nil {
				return nil, err
			}
			u, _ := strconv.Unquote(q)
			cur.WriteString(u)
			in = true
			s = s[len(q):]
		default:
			cur.WriteByte(c)
			in = true
			s = s[1:]
		}
	}
	if in {
		out = append(out, cur.String())
	}
	return out, nil
}

// diff gives the first lines that differ, with some lines around them.
func diff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := 0; i < max(len(w), len(g)); i++ {
		var a, b string
		if i < len(w) {
			a = w[i]
		}
		if i < len(g) {
			b = g[i]
		}
		if a != b {
			from := max(0, i-3)
			var out strings.Builder
			for j := from; j < i; j++ {
				out.WriteString("  " + w[j] + "\n")
			}
			for j := i; j < min(len(w), i+8); j++ {
				out.WriteString("- " + w[j] + "\n")
			}
			for j := i; j < min(len(g), i+8); j++ {
				out.WriteString("+ " + g[j] + "\n")
			}
			return fmt.Sprintf("first difference at line %d:\n%s", i+1, out.String())
		}
	}
	return "no difference"
}
