package sim

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/app"
	"github.com/danielbodart/tally/internal/cli"
	"github.com/danielbodart/tally/internal/modules/hid"
	"github.com/danielbodart/tally/internal/surface"
)

// Usage is the usage text of `tally sim`.
const Usage = `usage:
  tally sim --config FILE [--speed N] [--deep DURATION] [--no-deck] [--virtual-inputs]
            [--program FILE]
      run the deck with a simulated play room in place of the Denon,
      the CEC bus and the IR unit. --speed N makes each delay N times
      shorter (default 1). --deep is the time from light to deep standby
      of the Sky puck (default 330s). The surfaces of the config, such
      as a remote, start too. No Stream Deck is necessary; --no-deck
      does not look for one. The trackpad, the keyboard and the gamepad
      of a remote only write the log; with --virtual-inputs they work on this
      computer. --program is the program for a Harmony remote: a remote
      with another one gets it. Type help on stdin for the room commands.`

// Main runs `tally sim` with the arguments after "sim", and gives the
// exit code. It runs the normal daemon (`tally --config FILE`) with the
// wiring of app.With and the drivers of a Room. Each line of stdin is a
// room command (see Room.Control). The configuration mode keeps its
// overrides in $XDG_STATE_HOME/tally-sim, so the desk's overrides stay
// as they are.
func Main(version string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	o, err := parseArgs(args)
	if err != nil {
		fmt.Fprintln(stderr, "tally sim: "+err.Error())
		fmt.Fprintln(stderr, Usage)
		return 2
	}
	if o.help {
		fmt.Fprintln(stdout, Usage)
		return 0
	}
	mu := &sync.Mutex{}
	out := &lines{w: stderr, mu: mu}
	t := DefaultTimings()
	t.SkyDeep = o.deep
	room := New(Options{Clock: clock.Real(), Timings: t.Faster(o.speed), Log: out.line})
	if err := room.Listen(); err != nil {
		fmt.Fprintln(stderr, "tally sim: "+err.Error())
		return 1
	}
	defer func() { _ = room.Close() }()
	if err := separateState(); err != nil {
		fmt.Fprintln(stderr, "tally sim: "+err.Error())
		return 1
	}
	out.line("room: simulated, " + strconv.FormatFloat(o.speed, 'f', -1, 64) + "x speed; type help for the room commands")
	for _, l := range room.Status() {
		out.line("room: " + l)
	}
	go controls(room, stdin, &lines{w: stdout, mu: mu})
	var program []byte
	if o.program != "" {
		if program, err = os.ReadFile(o.program); err != nil {
			fmt.Fprintln(stderr, "tally sim: "+err.Error())
			return 1
		}
	}
	system := func(log func(string)) cli.System {
		d := room.Drivers()
		d.HID = hid.LogOnly()
		sys := app.With(log, d)
		sys.Surfaces = true
		sys.RemoteProgram = program
		if o.noDeck {
			sys.Decks = surface.None{}
		}
		return sys
	}
	run := []string{"run", "--config", o.config}
	if o.virtualInputs {
		run = append(run, "--virtual-inputs")
	}
	return cli.Main(version, system, run, stdout, out)
}

// controls reads room commands from in, one a line, until it ends.
func controls(room *Room, in io.Reader, out *lines) {
	sc := bufio.NewScanner(in)
	for sc.Scan() {
		if reply := room.Control(sc.Text()); reply != "" {
			out.line(reply)
		}
	}
}

// separateState points $XDG_STATE_HOME to a directory of the simulator,
// so the theme overrides of the simulated deck do not change those of
// the desk.
func separateState() error {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		base = filepath.Join(home, ".local", "state")
	}
	return os.Setenv("XDG_STATE_HOME", filepath.Join(base, "tally-sim"))
}

type options struct {
	config string
	speed  float64
	deep   time.Duration
	help   bool
	noDeck bool
	// virtualInputs is the same flag of the daemon.
	virtualInputs bool
	// program is a file with the program for a remote, or "".
	program string
}

func parseArgs(args []string) (options, error) {
	o := options{speed: 1, deep: DefaultTimings().SkyDeep}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--help" || a == "-h" {
			o.help = true
			return o, nil
		}
		if a == "--no-deck" {
			o.noDeck = true
			continue
		}
		if a == "--virtual-inputs" {
			o.virtualInputs = true
			continue
		}
		if !strings.HasPrefix(a, "--") {
			return o, fmt.Errorf("unknown argument %q", a)
		}
		name, value, ok := strings.Cut(a, "=")
		if name != "--config" && name != "--speed" && name != "--deep" && name != "--program" {
			return o, fmt.Errorf("unknown flag %s", name)
		}
		if !ok {
			if i+1 >= len(args) {
				return o, fmt.Errorf("%s needs a value", name)
			}
			i++
			value = args[i]
		}
		switch name {
		case "--config":
			o.config = value
		case "--program":
			o.program = value
		case "--speed":
			s, err := strconv.ParseFloat(value, 64)
			if err != nil || s <= 0 {
				return o, fmt.Errorf("--speed must be a number above 0, such as 4")
			}
			o.speed = s
		case "--deep":
			d, err := time.ParseDuration(value)
			if err != nil || d <= 0 {
				return o, fmt.Errorf("--deep must be a duration above 0, such as 60s")
			}
			o.deep = d
		}
	}
	if o.config == "" {
		return o, fmt.Errorf("--config is required")
	}
	return o, nil
}

// lines writes whole lines to w. The lines of stdout and stderr share
// mu, as they go to one terminal.
type lines struct {
	w  io.Writer
	mu *sync.Mutex
}

func (l *lines) line(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintln(l.w, s)
}

// Write is for the log of tally, which writes whole lines too.
func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
