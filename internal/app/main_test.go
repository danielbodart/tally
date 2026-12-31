package app

import (
	"os"
	"os/signal"
	"syscall"
	"testing"

	"github.com/danielbodart/tally/internal/testkit"
)

// Go reads the signals in a goroutine that starts at the first Notify
// and never ends. It starts here, before Main counts the goroutines.
func TestMain(m *testing.M) {
	c := make(chan os.Signal, 1)
	signal.Notify(c, syscall.SIGTERM)
	signal.Stop(c)
	os.Exit(testkit.Main(m))
}
