package svgicon_test

import (
	"os"
	"testing"

	"github.com/danielbodart/tally/internal/testkit"
)

// No goroutine of a test lives on: see testkit.Main. The test package is
// external, as testkit imports theme, and theme imports svgicon.
func TestMain(m *testing.M) { os.Exit(testkit.Main(m)) }
