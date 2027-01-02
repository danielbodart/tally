package sim

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseArgs(t *testing.T) {
	o, err := parseArgs([]string{"--config", "a.json", "--speed=4", "--deep", "90s"})
	if err != nil || o.config != "a.json" || o.speed != 4 || o.deep != 90*time.Second {
		t.Errorf("parse: %+v, %v", o, err)
	}
	if o, err := parseArgs([]string{"--no-deck", "--virtual-inputs", "--config", "a.json", "--program", "p"}); err != nil || !o.noDeck || !o.virtualInputs || o.program != "p" {
		t.Errorf("--no-deck --virtual-inputs: %+v, %v", o, err)
	}
	for _, c := range []struct {
		args []string
		err  string
	}{
		{nil, "--config is required"},
		{[]string{"--config"}, "--config needs a value"},
		{[]string{"--config", "a", "--speed", "0"}, "--speed must be a number above 0, such as 4"},
		{[]string{"--config", "a", "--deep", "soon"}, "--deep must be a duration above 0, such as 60s"},
		{[]string{"--config", "a", "--fast"}, "unknown flag --fast"},
		{[]string{"run"}, `unknown argument "run"`},
	} {
		if _, err := parseArgs(c.args); err == nil || err.Error() != c.err {
			t.Errorf("%q: %v, want %s", c.args, err, c.err)
		}
	}
}

func TestMainErrors(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	var out, errs bytes.Buffer
	if code := Main("test", []string{"--help"}, strings.NewReader(""), &out, &errs); code != 0 || out.String() != Usage+"\n" {
		t.Errorf("--help: code %d, stdout %q", code, out.String())
	}
	out.Reset()
	if code := Main("test", nil, strings.NewReader(""), &out, &errs); code != 2 || !strings.HasPrefix(errs.String(), "tally sim: --config is required\n") {
		t.Errorf("no config: code %d, stderr %q", code, errs.String())
	}
	errs.Reset()
	missing := filepath.Join(t.TempDir(), "missing.json")
	if code := Main("test", []string{"--config", missing}, strings.NewReader(""), &out, &errs); code != 1 {
		t.Errorf("missing config: code %d, stderr %q", code, errs.String())
	}
	for _, want := range []string{"room: simulated, 1x speed", "room: sky: deep standby, not on the bus", "tally: "} {
		if !strings.Contains(errs.String(), want) {
			t.Errorf("stderr %q, want %q in it", errs.String(), want)
		}
	}
}
