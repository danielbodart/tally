package testkit

import (
	"fmt"
	"os"
	"runtime"
	"runtime/pprof"
	"testing"
	"time"
)

// leakWait is how long Main waits for the goroutines of the tests to
// end. A goroutine that ends at a cancel ends soon after it.
const leakWait = 5 * time.Second

// Main runs the tests of a package, as m.Run, and then checks that no
// goroutine of the tests is left. A goroutine that is left keeps all
// that it reaches, for example a whole engine: the memory of a test run
// with -test.count then grows with the count. Use it in TestMain:
//
//	func TestMain(m *testing.M) { os.Exit(testkit.Main(m)) }
//
// On a leak it writes the goroutines to stderr and gives 1.
func Main(m *testing.M) int {
	base := runtime.NumGoroutine()
	code := m.Run()
	if code != 0 {
		return code
	}
	for end := time.Now().Add(leakWait); runtime.NumGoroutine() > base; {
		if time.Now().After(end) {
			fmt.Fprintf(os.Stderr, "testkit: %d goroutines at the start, %d after the tests:\n", base, runtime.NumGoroutine())
			_ = pprof.Lookup("goroutine").WriteTo(os.Stderr, 1)
			return 1
		}
		time.Sleep(10 * time.Millisecond)
	}
	return 0
}
