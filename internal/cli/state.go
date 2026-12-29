package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/platform"
)

// The overrides of the configuration mode: the values that differ from
// the config, in the shape of the config, in the state directory. The
// config of a Nix user is read-only, so the mode cannot change it.

// stateFile gives the path of the overrides file:
// $XDG_STATE_HOME/tally/theme.json, or ~/.local/state/tally/theme.json.
func stateFile() string {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "tally", "theme.json")
}

// withOverrides gives the config with the overrides of the file on top.
// A missing file gives the config as it is. A file that cannot be read
// or does not pass the checks is logged in one line and ignored.
func (e *env) withOverrides(cfg *config.Config) *config.Config {
	file := e.stateFile()
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg
	}
	if err == nil {
		var l config.Look
		if l, err = config.ParseOverrides(data, cfg.Look()); err == nil {
			e.log("overrides from " + file)
			return cfg.WithLook(l)
		}
	}
	e.log("ignored the overrides in " + file + ": " + err.Error())
	return cfg
}

// saveOverrides writes the values of l that differ from base to the
// file, as one atomic change: a temporary file, then a rename. With no
// difference it removes the file.
func saveOverrides(file string, base, l config.Look) error {
	if base == l {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".theme-*.json")
	if err != nil {
		return err
	}
	_, err = tmp.Write(config.OverridesJSON(base, l))
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), file)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

// theme is `tally theme`: it prints the overrides as JSON, to copy into
// the config. With --config it checks them against that config first.
// With --reset it removes the file.
func (e *env) theme(args []string) error {
	file := e.stateFile()
	if slices.Contains(args, "--reset") {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		e.print("removed " + file)
		return nil
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		e.print("{}")
		return nil
	}
	if err != nil {
		return err
	}
	base := config.Look{}
	path, hasPath, err := flag(args, "--config")
	if err != nil {
		return err
	}
	if hasPath {
		mods, err := modules(e.commands, platform.Set{})
		if err != nil {
			return err
		}
		cfg, err := config.Load(path, mods)
		if err != nil {
			return err
		}
		base = cfg.Look()
	} else {
		empty, _ := config.Parse([]byte(`{"version": 2}`), nil)
		base = empty.Look()
	}
	l, err := config.ParseOverrides(data, base)
	if err != nil {
		return errors.New(file + ": " + err.Error())
	}
	// Written again from the values, so the output is in the long forms
	// and only holds real differences.
	out := config.OverridesJSON(base, l)
	e.print(string(out[:len(out)-1]))
	return nil
}
