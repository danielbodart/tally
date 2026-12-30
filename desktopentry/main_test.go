package desktopentry

import (
	"os"
	"testing"

	"github.com/danielbodart/tally/internal/testkit"
)

// No goroutine of a test lives on: see testkit.Main.
func TestMain(m *testing.M) { os.Exit(testkit.Main(m)) }
