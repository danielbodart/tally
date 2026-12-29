package cli

import (
	"syscall"
	"testing"

	"github.com/danielbodart/tally/internal/modules/ir"
	"github.com/danielbodart/tally/internal/modules/ir/lirctest"
)

// `tally ir learn` is the command of the ir module (module.Commander):
// it needs no config, and it runs until a signal.
func TestModuleCommand(t *testing.T) {
	f := newFixture(t)
	d := lirctest.New("/dev/lirc0", lirctest.MCE())
	f.env.system = func(func(string)) System {
		return testSystem(parts{ir: ir.Options{Open: lirctest.NewBus(d).Open}})
	}
	code := make(chan int, 1)
	go func() { code <- f.run("ir", "learn") }()
	f.stderr.wait(t, "listening on /dev/lirc0: press each key of the remote; Ctrl+C ends")
	d.Play(+100, -200, +300)
	f.stdout.wait(t, "raw +100 -200 +300 x1")
	f.sigs <- syscall.SIGINT
	if c := <-code; c != 0 {
		t.Errorf("code %d: %s", c, f.stderr.text())
	}
}

func TestModuleCommandError(t *testing.T) {
	f := newFixture(t)
	if c := f.run("ir", "send"); c != 1 {
		t.Errorf("code %d", c)
	}
	if got, want := f.stderr.text(), "tally: ir: the command is `tally ir learn [--device PATH]`\n"; got != want {
		t.Errorf("stderr %q, want %q", got, want)
	}
}
