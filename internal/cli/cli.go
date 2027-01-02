// Package cli is tally's command line: the daemon, check, render and
// calibrate, with the usage text and exit codes of the TypeScript tally
// (src/main.ts).
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/player/secure"
	"github.com/danielbodart/tally/internal/radio"
	"github.com/danielbodart/tally/internal/surface"
	"github.com/danielbodart/tally/look/render"
	"github.com/danielbodart/tally/look/render/raster"
	"github.com/danielbodart/tally/look/render/textwidth"
)

// Usage is the usage text, as the TS wrote it.
const Usage = `usage:
  tally --config FILE [--surfaces] [--virtual-inputs]
                                            run the daemon; --surfaces also starts
                                            the surfaces beside the deck;
                                            --virtual-inputs makes a mouse, a
                                            keyboard and a gamepad on this computer
                                            for the apps of a remote (Linux)
  tally check --config FILE                 check the config and exit
  tally render --config FILE --out DIR [--live] [--faces] [--config-mode]
                                            draw every face as PNG files
  tally calibrate [--config FILE] [--inset N] [--offset-x N] [--offset-y N] [--out DIR]
                                            show the test pattern on every key
  tally theme [--config FILE] [--reset]     print the saved overrides of the
                                            configuration mode, or remove them
  tally radio --surface <name> [--replace]  check the radio dongle of a remote, pair
                                            it if necessary, and measure
  tally --version`

// System is the wiring of one system: the modules and the decks. A
// main.go gives it to Main. The library level of tally is a main.go
// with its own System; see examples/avdeck.
type System struct {
	// Modules are the modules, in the order of the wiring: the overlays
	// of a slot apply in this order (see module.Overlay). The config
	// chooses which of them mount.
	Modules []module.Module
	// Decks finds and opens the decks.
	Decks surface.Opener
	// Close ends the connections of the drivers. Call it once, at the
	// end. It can be nil.
	Close func()
	// Surfaces starts the surfaces of the config beside the deck, as the
	// flag --surfaces does.
	Surfaces bool
	// RemoteProgram is the program for a Harmony remote. A remote with
	// another one gets it, if the config allows that. nil is none.
	RemoteProgram []byte
	// VirtualInputs, when it is not nil, takes the place of the module with
	// the same name for the flag --virtual-inputs.
	VirtualInputs module.Module
}

// Main runs tally with the arguments (without the program name) and
// gives the exit code: 0 success, 1 an error, 2 a usage error. system
// gives the wiring. It must do no I/O: a driver opens only when its
// module mounts or reads, so `tally check` and `tally render` touch no
// device.
func Main(version string, system func(log func(string)) System, args []string, stdout, stderr io.Writer) int {
	e := newEnv(version, stdout, stderr)
	e.system = system
	return e.main(args)
}

// env is what a command uses from the system. Tests replace its parts.
type env struct {
	version string
	mu      sync.Mutex // one line at a time on stdout and stderr
	stdout  io.Writer
	stderr  io.Writer
	// system gives the wiring.
	system func(log func(string)) System
	// virtualInputs is the flag --virtual-inputs.
	virtualInputs bool
	// signals gives the channel of SIGINT and SIGTERM, and a function
	// that stops it.
	signals func() (<-chan os.Signal, func())
	clock   clock.Clock
	// artDir is the directory of the cover cache.
	artDir func() string
	// stateFile is the overrides file of the configuration mode.
	stateFile func() string
	// listen opens the carrier of a remote at an address of tally.
	// With radio, tally tells the remote that it can use its radio.
	listen func(addr, remote string, radio bool) (secure.Below, error)
	// radio makes the carrier of a remote over a dongle.
	radio func(dongle string, clk clock.Clock, log func(string)) secure.Below
}

func newEnv(version string, stdout, stderr io.Writer) *env {
	return &env{
		version: version,
		stdout:  stdout,
		stderr:  stderr,
		signals: func() (<-chan os.Signal, func()) {
			c := make(chan os.Signal, 2)
			signal.Notify(c, syscall.SIGINT, syscall.SIGTERM)
			return c, func() { signal.Stop(c) }
		},
		clock:     clock.Real(),
		artDir:    artDir,
		stateFile: stateFile,
		listen:    listenUDP,
		radio:     radio.Dongle,
	}
}

// log writes one line to stderr, which the journal keeps.
func (e *env) log(s string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	fmt.Fprintln(e.stderr, s)
}

// print writes one line to stdout.
func (e *env) print(s string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	fmt.Fprintln(e.stdout, s)
}

// usageError is a wrong command line. Its text goes before the usage.
type usageError string

func (u usageError) Error() string { return string(u) }

func (e *env) main(args []string) int {
	err := e.dispatch(args)
	var u usageError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &u):
		if u != "" {
			e.log("tally: " + string(u))
		}
		e.log(e.usage())
		return 2
	default:
		e.log("tally: " + err.Error())
		return 1
	}
}

// dispatch handles the arguments in the order of the TS: --version, then
// --help, then the command. Every command but calibrate and theme needs
// --config, and that check comes before the check of the command's name.
func (e *env) dispatch(args []string) error {
	if slices.Contains(args, "--version") {
		e.print(e.version)
		return nil
	}
	if slices.Contains(args, "--help") || slices.Contains(args, "-h") {
		e.print(e.usage())
		return nil
	}
	// As the TS "args[0] && ...": an empty first argument is not a
	// command name, so it gives "run".
	command := "run"
	if len(args) > 0 && args[0] != "" && !strings.HasPrefix(args[0], "--") {
		command = args[0]
	}
	switch command {
	case "calibrate":
		return e.calibrate(args)
	case "theme":
		return e.theme(args)
	case "radio":
		return radio.Command(args[1:], func(s string) secure.Store { return e.keyFile(s) }, e.print)
	case "run", "check", "render":
	default:
		if ran, err := e.moduleCommand(command, args[1:]); ran {
			return err
		}
	}
	path, ok, err := flag(args, "--config")
	if err != nil {
		return err
	}
	if !ok {
		return usageError("--config is required")
	}
	switch command {
	case "run":
		e.virtualInputs = slices.Contains(args, "--virtual-inputs")
		return e.daemon(path, slices.Contains(args, "--surfaces"))
	case "check":
		mods, done, err := e.modules()
		if err != nil {
			return err
		}
		defer done()
		if _, err := config.Load(path, mods); err != nil {
			return err
		}
		e.print(path + ": ok")
		return nil
	case "render":
		return e.render(args, path)
	default:
		return usageError("'" + command + "' is not a command")
	}
}

// usage gives the usage text, with the commands of the modules (see
// module.Commander) at the end.
func (e *env) usage() string {
	sys := e.system(e.log)
	if sys.Close != nil {
		defer sys.Close()
	}
	u := Usage
	for _, m := range sys.Modules {
		if c, ok := m.(module.Commander); ok {
			u += "\n" + c.Usage()
		}
	}
	return u
}

// moduleCommand runs `tally <module> ...` for a module with its own
// command line (module.Commander) until it ends or a signal comes. ran
// is false when no module has the name.
func (e *env) moduleCommand(name string, args []string) (ran bool, err error) {
	sys := e.system(e.log)
	if sys.Close != nil {
		defer sys.Close()
	}
	for _, m := range sys.Modules {
		c, ok := m.(module.Commander)
		if !ok || m.Name() != name {
			continue
		}
		sigs, stopSignals := e.signals()
		defer stopSignals()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			select {
			case <-sigs:
				cancel()
			case <-ctx.Done():
			}
		}()
		return true, c.Command(ctx, args, e.print, e.log)
	}
	return false, nil
}

// open gives the wiring and the registry of its modules. Call the
// System's Close once, at the end.
func (e *env) open() (System, *module.Registry, error) {
	sys := e.system(e.log)
	if e.virtualInputs {
		i := -1
		if v := sys.VirtualInputs; v != nil {
			i = slices.IndexFunc(sys.Modules, func(m module.Module) bool { return m.Name() == v.Name() })
		}
		if i < 0 {
			if sys.Close != nil {
				sys.Close()
			}
			return sys, nil, errors.New("--virtual-inputs: this tally cannot make them")
		}
		sys.Modules = slices.Clone(sys.Modules)
		sys.Modules[i] = sys.VirtualInputs
	}
	mods, err := module.NewRegistry(sys.Modules...)
	if err != nil && sys.Close != nil {
		sys.Close()
	}
	return sys, mods, err
}

// modules gives the registry of the modules, for the commands that only
// check or draw the config. done ends the drivers; they never open.
func (e *env) modules() (mods *module.Registry, done func(), err error) {
	sys, mods, err := e.open()
	if err != nil {
		return nil, nil, err
	}
	return mods, func() {
		if sys.Close != nil {
			sys.Close()
		}
	}, nil
}

// flag gives the value after the first name in args. A missing value, or
// one that starts with "--", is a usage error.
func flag(args []string, name string) (string, bool, error) {
	i := slices.Index(args, name)
	if i < 0 {
		return "", false, nil
	}
	if i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
		return "", false, usageError(name + " needs a value")
	}
	return args[i+1], true, nil
}

// drawing gives the renderer and the rasterizer, with the embedded fonts.
func drawing() (render.Renderer, render.Rasterizer, error) {
	m, err := textwidth.New()
	if err != nil {
		return render.Renderer{}, nil, err
	}
	rs, err := raster.New()
	if err != nil {
		return render.Renderer{}, nil, err
	}
	return render.Renderer{M: m}, rs, nil
}

// signalName gives the name of a signal as Node gives it.
func signalName(s os.Signal) string {
	switch s {
	case syscall.SIGINT:
		return "SIGINT"
	case syscall.SIGTERM:
		return "SIGTERM"
	}
	return s.String()
}
