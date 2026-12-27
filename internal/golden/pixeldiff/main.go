// Command pixeldiff compares the PNG files of two `tally render` runs by
// the pixel rule of PORTING.md (gate G5): the TS run and the Go run. It is
// for scripts/parity.sh.
//
// usage: pixeldiff [-strict] [-v] TS_DIR GO_DIR
//
// The two directories must have the same file names. Each Go PNG must
// pass the rule against the TS PNG of the same name. A file that misses
// the rule but stays within the known residual (golden.Diff.Residual) is
// listed and does not fail, unless -strict is set. The exit code is 0 for
// a pass, 1 for a failure and 2 for a usage error.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/danielbodart/tally/internal/golden"
)

func main() {
	strict := flag.Bool("strict", false, "fail on each file that misses the rule, also within the residual")
	verbose := flag.Bool("v", false, "print the difference of each file")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: pixeldiff [-strict] [-v] TS_DIR GO_DIR")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 2 {
		flag.Usage()
		os.Exit(2)
	}
	os.Exit(run(flag.Arg(0), flag.Arg(1), *strict, *verbose))
}

func run(tsDir, goDir string, strict, verbose bool) int {
	tsFiles, err := pngs(tsDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	goFiles, err := pngs(goDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	failed := false
	if !slices.Equal(tsFiles, goFiles) {
		fmt.Printf("the files differ:\n  only TS: %v\n  only Go: %v\n", missing(tsFiles, goFiles), missing(goFiles, tsFiles))
		failed = true
	}
	pass, residual := 0, 0
	for _, name := range tsFiles {
		if !slices.Contains(goFiles, name) {
			continue
		}
		want, err := golden.ReadPNG(filepath.Join(tsDir, name))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		got, err := golden.ReadPNG(filepath.Join(goDir, name))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		d := golden.ComparePixels(want, got)
		switch {
		case d.Pass():
			pass++
			if verbose {
				fmt.Printf("pass      %s: %s\n", name, d)
			}
		case d.Residual() && !strict:
			residual++
			fmt.Printf("residual  %s: %s\n", name, d)
		default:
			failed = true
			fmt.Printf("FAIL      %s: %s\n", name, d)
		}
	}
	fmt.Printf("%s: %d files, %d pass, %d within the residual\n", goDir, len(tsFiles), pass, residual)
	if failed {
		return 1
	}
	return 0
}

// pngs gives the names of the PNG files in dir, sorted.
func pngs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".png") {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	return names, nil
}

// missing gives the names in a that are not in b.
func missing(a, b []string) []string {
	var out []string
	for _, n := range a {
		if !slices.Contains(b, n) {
			out = append(out, n)
		}
	}
	return out
}
