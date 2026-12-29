// Package cli is tally's command line: the daemon, check, render and
// calibrate, with the usage text and exit codes of the TypeScript tally
// (src/main.ts).
package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/platform"
	"github.com/danielbodart/tally/internal/render"
	"github.com/danielbodart/tally/internal/render/raster"
	"github.com/danielbodart/tally/internal/render/textwidth"
)

// Usage is the usage text, as the TS wrote it.
const Usage = `usage:
  tally --config FILE                       run the daemon
  tally check --config FILE                 check the config and exit
  tally render --config FILE --out DIR [--live] [--faces] [--config-mode]
                                            draw every face as PNG files
  tally calibrate [--config FILE] [--inset N] [--offset-x N] [--offset-y N] [--out DIR]
                                            show the test pattern on every key
  tally theme [--config FILE] [--reset]     print the saved overrides of the
                                            configuration mode, or remove them
  tally --version`

// Main runs tally with the arguments (without the program name) and
// gives the exit code: 0 success, 1 an error, 2 a usage error.
func Main(version string, args []string, stdout, stderr io.Writer) int {
	return newEnv(version, stdout, stderr).main(args)
}

// env is what a command uses from the system. Tests replace its parts.
type env struct {
	version string
	mu      sync.Mutex // one line at a time on stdout and stderr
	stdout  io.Writer
	stderr  io.Writer
	// platform gives the providers. Only the daemon, calibrate on the
	// deck and render --live call it.
	platform func(log func(string)) platform.Set
	// commands are the parts of the command module. The zero value runs
	// commands with os/exec.
	commands command.Options
	// signals gives the channel of SIGINT and SIGTERM, and a function
	// that stops it.
	signals func() (<-chan os.Signal, func())
	clock   clock.Clock
	// artDir is the directory of the cover cache.
	artDir func() string
	// stateFile is the overrides file of the configuration mode.
	stateFile func() string
}

func newEnv(version string, stdout, stderr io.Writer) *env {
	return &env{
		version:  version,
		stdout:   stdout,
		stderr:   stderr,
		platform: platform.New,
		signals: func() (<-chan os.Signal, func()) {
			c := make(chan os.Signal, 2)
			signal.Notify(c, syscall.SIGINT, syscall.SIGTERM)
			return c, func() { signal.Stop(c) }
		},
		clock:     clock.Real(),
		artDir:    artDir,
		stateFile: stateFile,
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
		e.log(Usage)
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
		e.print(Usage)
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
		return e.daemon(path)
	case "check":
		mods, err := modules(e.commands, platform.Set{})
		if err != nil {
			return err
		}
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
