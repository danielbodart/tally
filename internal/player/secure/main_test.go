package secure

import (
	"flag"
	"os"
	"testing"

	"github.com/danielbodart/tally/internal/testkit"
)

// No goroutine of a test lives on: see testkit.Main. The ones of a fuzz run do.
func TestMain(m *testing.M) {
	flag.Parse()
	if flag.Lookup("test.fuzz").Value.String() != "" {
		os.Exit(m.Run())
	}
	os.Exit(testkit.Main(m))
}
