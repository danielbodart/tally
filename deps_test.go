package main

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// self is the path of this Go module.
const self = "github.com/danielbodart/tally"

// goFile is one Go file of the repository, without its tests, and the
// packages that it imports.
type goFile struct {
	// pkg is the directory of the package, from the root: for example
	// "internal/modules/audio".
	pkg     string
	name    string
	tagged  bool // the file has a //go:build line
	imports []string
}

// own gives the directory of a tally package in an import path, or "".
func own(imp string) string {
	if rest, ok := strings.CutPrefix(imp, self+"/"); ok {
		return rest
	}
	return ""
}

// under tells whether pkg is dir or a package below it.
func under(pkg, dir string) bool { return pkg == dir || strings.HasPrefix(pkg, dir+"/") }

// sourceFiles parses the imports of every Go file below root, but the
// tests and testdata. It reads every file, whatever its system, so the
// rules hold for every system.
func sourceFiles(t *testing.T, root string) []goFile {
	t.Helper()
	var out []goFile
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (name == "testdata" || strings.HasPrefix(name, ".") || name == "dist") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly|parser.ParseComments)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		g := goFile{pkg: filepath.ToSlash(rel), name: name}
		for _, c := range f.Comments {
			for _, l := range c.List {
				if strings.HasPrefix(l.Text, "//go:build ") {
					g.tagged = true
				}
			}
		}
		for _, s := range f.Imports {
			p, err := strconv.Unquote(s.Path.Value)
			if err != nil {
				return err
			}
			g.imports = append(g.imports, p)
		}
		out = append(out, g)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// allowOnly is a rule: the packages below dir import only the tally
// packages of allowed (and their own children).
type allowOnly struct {
	dir     string
	allowed []string
}

// public are the trees of the public packages, below the module root.
// They import no package of internal/: see docs/building-blocks.md,
// "Public packages".
var public = []string{"clock", "retry", "jsfmt", "desktopentry", "driver", "look"}

// isPublic tells whether pkg is a public package.
func isPublic(pkg string) bool {
	first, _, _ := strings.Cut(pkg, "/")
	return slices.Contains(public, first)
}

// The core building blocks import only these tally packages
// (docs/architecture.md, "Dependency rules").
var coreRules = []allowOnly{
	{"internal/state", nil},
	{"internal/jsonx", []string{"jsfmt"}},
	{"internal/core", []string{"clock", "internal/state"}},
	{"internal/module", []string{"internal/core", "internal/state", "clock", "internal/jsonx", "jsfmt", "look/view"}},
	{"internal/face", []string{"look/view", "look/theme", "jsfmt", "internal/state"}},
	{"internal/panel", []string{"look/view", "internal/face", "jsfmt", "internal/state"}},
	// The look turns a view into pixels. It knows no tally package but
	// the JavaScript formats of its numbers.
	{"look", []string{"look", "jsfmt"}},
	// A driver knows no tally package but the clock, the restart loop and
	// the names of the desktop files.
	{"driver", []string{"clock", "retry", "desktopentry"}},
	{"desktopentry", nil},
	// A module imports the contracts, the look of its overlays and a
	// driver. The driver rules are in TestModuleIndependence.
	{"internal/modules", []string{"internal/core", "internal/module", "internal/state", "clock", "retry",
		"internal/jsonx", "jsfmt", "look/view", "look/theme", "driver"}},
}

// never are the tally packages that the packages below dir never import.
var never = []struct {
	dir   string
	never []string
}{
	{"internal/engine", []string{"internal/modules", "driver", "look/render", "internal/surface", "internal/cli", "internal/app"}},
	{"internal/config", []string{"internal/modules", "driver", "internal/engine", "look/render", "internal/surface",
		"internal/cli", "internal/app"}},
	{"internal/cli", []string{"internal/modules", "driver", "internal/app"}},
	{"internal/player", []string{"internal/engine", "internal/modules", "driver", "internal/config", "internal/surface", "internal/cli", "internal/app"}},
}

// codecs are the drivers with no system integration, and the one
// module of each: they only encode and decode a wire format, so they
// work on every system. Any file of that module can import them, not
// only its adapter file. Another module cannot.
var codecs = []struct{ driver, module string }{{"driver/ir", "internal/modules/ir"}}

// simulator is the simulator of the play room (docs/simulator.md). It
// is wiring: it takes the place of the drivers of the room. It may read
// the wire format of a codec driver, as a real device reads the IR
// frames. It imports no other driver.
const simulator = "internal/app/sim"

// codecDrivers gives the drivers of codecs.
func codecDrivers() []string {
	var out []string
	for _, c := range codecs {
		out = append(out, c.driver)
	}
	return out
}

// pure are the packages with no system integration: no command, no
// D-Bus, no HID, no network.
var pure = append([]string{"look", "internal/player/wire", "internal/player/link", "internal/player/secure", "internal/player/update", "jsfmt", "clock", "retry", "desktopentry", "internal/input", "internal/jsonx", "internal/state",
	"internal/core", "internal/module", "internal/face", "internal/panel", "internal/config", "internal/engine"},
	codecDrivers()...)

// codecOf tells whether a package of a module imports the codec driver
// of that module.
func codecOf(driver, pkg string) bool {
	return slices.ContainsFunc(codecs, func(c struct{ driver, module string }) bool {
		return under(driver, c.driver) && moduleOf(pkg) == c.module
	})
}

// system tells whether an import is a system integration.
func system(imp string) bool {
	switch {
	case imp == "os/exec", imp == "syscall", imp == "net", strings.HasPrefix(imp, "net/"),
		strings.HasPrefix(imp, "github.com/godbus/"), strings.HasPrefix(imp, "github.com/jfreymuth/"):
		return true
	}
	p := own(imp)
	return under(p, "driver")
}

// TestModuleIndependence enforces the delete test: a module is its
// package and its line in each wiring file, and nothing else imports it.
// It also enforces the dependency rules of docs/architecture.md.
func TestModuleIndependence(t *testing.T) {
	files := sourceFiles(t, ".")
	if len(files) == 0 {
		t.Fatal("no Go files")
	}
	for _, v := range violations(files) {
		t.Error(v)
	}
}

// violations gives one line for each broken rule.
func violations(files []goFile) []string {
	var out []string
	bad := func(f goFile, imp, why string) {
		out = append(out, f.pkg+"/"+f.name+" imports "+imp+": "+why)
	}
	owners := map[string]map[string]bool{} // driver -> the packages that import it
	for _, f := range files {
		for _, imp := range f.imports {
			p := own(imp)
			mod, same := moduleOf(p), moduleOf(p) != "" && moduleOf(p) == moduleOf(f.pkg)
			if mod != "" && !same && moduleOf(f.pkg) == "" && !under(f.pkg, "internal/app") && !under(f.pkg, "examples") {
				bad(f, imp, "only the wiring (internal/app, examples) imports a module")
			}
			if mod != "" && !same && moduleOf(f.pkg) != "" {
				bad(f, imp, "a module never imports another module")
			}
			// The deck driver belongs to the deck adapter, below.
			simCodec := under(f.pkg, simulator) && slices.ContainsFunc(codecDrivers(), func(d string) bool { return under(p, d) })
			// The RF dongle belongs to the carrier of a remote, below too.
			if p != "" && under(p, "driver") && !under(p, "driver/streamdeck") && !under(p, "driver/harmonyrf") && !under(f.pkg, "driver") && !simCodec {
				if !under(f.pkg, "internal/modules") {
					bad(f, imp, "only a module imports a driver")
				} else if f.name != "net.go" && !f.tagged && !hasSystemSuffix(f.name) && !codecOf(p, f.pkg) {
					bad(f, imp, "only the adapter file of a module imports its driver: a file of one system, or net.go")
				}
				if owners[p] == nil {
					owners[p] = map[string]bool{}
				}
				owners[p][f.pkg] = true
			}
			if under(p, "driver/streamdeck") && !under(f.pkg, "driver/streamdeck") && f.pkg != "internal/surface" {
				bad(f, imp, "only internal/surface imports driver/streamdeck")
			}
			if under(p, "driver/harmonyrf") && !under(f.pkg, "driver/harmonyrf") && !under(f.pkg, "internal/radio") {
				bad(f, imp, "only internal/radio imports driver/harmonyrf")
			}
			if isPublic(f.pkg) && under(p, "internal") {
				bad(f, imp, "a public package imports no package of internal/")
			}
			for _, r := range coreRules {
				// A package may import its own children, and a test
				// helper is free but for the module rules above.
				if !under(f.pkg, r.dir) || p == "" || under(p, f.pkg) || helper(f.pkg) {
					continue
				}
				ok := false
				for _, a := range r.allowed {
					ok = ok || under(p, a)
				}
				if !ok {
					bad(f, imp, r.dir+" imports only "+strings.Join(r.allowed, ", "))
				}
			}
			for _, r := range never {
				if !under(f.pkg, r.dir) {
					continue
				}
				for _, n := range r.never {
					if under(p, n) {
						bad(f, imp, r.dir+" never imports "+n)
					}
				}
			}
			for _, d := range pure {
				if under(f.pkg, d) && system(imp) {
					bad(f, imp, d+" uses no system integration")
				}
			}
		}
	}
	for d, by := range owners {
		if len(by) > 1 {
			var names []string
			for p := range by {
				names = append(names, p)
			}
			slices.Sort(names)
			out = append(out, d+" is imported by "+strings.Join(names, ", ")+": a driver belongs to one module")
		}
	}
	slices.Sort(out)
	return out
}

// moduleOf gives the directory of the module of a package, or "" for a
// package outside internal/modules: "internal/modules/atem" for
// "internal/modules/atem/atemtest".
func moduleOf(pkg string) string {
	parts := strings.Split(pkg, "/")
	if len(parts) < 3 || parts[0] != "internal" || parts[1] != "modules" {
		return ""
	}
	return strings.Join(parts[:3], "/")
}

// helper tells whether a package holds fakes for tests only, as
// net/http/httptest does: its name ends in "test", as modtest and
// atemtest.
func helper(pkg string) bool {
	return strings.HasSuffix(pkg[strings.LastIndex(pkg, "/")+1:], "test")
}

// hasSystemSuffix tells whether a file name ends in the name of a system,
// as Go reads it: "pulse_linux.go".
func hasSystemSuffix(name string) bool {
	base := strings.TrimSuffix(name, ".go")
	for _, s := range []string{"linux", "windows", "darwin", "freebsd", "openbsd", "netbsd"} {
		if strings.HasSuffix(base, "_"+s) {
			return true
		}
	}
	return false
}

// The rules catch what they say: one planted import for each rule.
func TestViolations(t *testing.T) {
	m := func(pkg, name string, imps ...string) goFile {
		for i, p := range imps {
			if first, _, _ := strings.Cut(p, "/"); first == "internal" || slices.Contains(public, first) {
				imps[i] = self + "/" + p
			}
		}
		return goFile{pkg: pkg, name: name, imports: imps}
	}
	for _, c := range []struct {
		file goFile
		want string
	}{
		{m("internal/modules/audio", "audio.go", "internal/modules/media"), "a module never imports another module"},
		{m("internal/modules/audio", "audio.go", "internal/engine"), "internal/modules imports only"},
		{m("internal/modules/audio", "audio.go", "driver/pulse"), "only the adapter file"},
		{m("internal/engine", "engine.go", "internal/modules/audio"), "internal/engine never imports internal/modules"},
		{m("internal/engine", "engine.go", "driver/pulse"), "only a module imports a driver"},
		{m("internal/config", "config.go", "internal/modules/headset"), "internal/config never imports internal/modules"},
		{m("internal/cli", "cli.go", "internal/modules/media"), "only the wiring"},
		{m("internal/player", "player.go", "internal/config"), "internal/player never imports internal/config"},
		{m("driver/pulse", "pulse_linux.go", "internal/state"), "driver imports only"},
		{m("driver/pulse", "pulse_linux.go", "internal/modules/audio"), "only the wiring"},
		{m("internal/core", "core.go", "internal/config"), "internal/core imports only"},
		{m("internal/state", "state.go", "look/view"), "internal/state imports only"},
		{m("internal/engine", "engine.go", "os/exec"), "uses no system integration"},
		{m("look/view", "view.go", "driver/streamdeck"), "only internal/surface imports"},
		{m("internal/player", "player.go", "driver/harmonyrf"), "only internal/radio imports"},
		{m("look/render", "render.go", "internal/face"), "a public package imports no package of internal/"},
		{m("driver/atem", "atem.go", "internal/core"), "a public package imports no package of internal/"},
		{m("clock", "clock.go", "internal/testkit"), "a public package imports no package of internal/"},
		{m("look/render", "render.go", "driver/atem"), "look imports only"},
		{m("look/render", "render.go", "os/exec"), "uses no system integration"},
		{m("internal/testkit", "testkit.go", "internal/modules/atem"), "only the wiring"},
		{m("internal/modules/atem/atemtest", "atemtest.go", "internal/modules/media"), "a module never imports another module"},
		{m("driver/ir", "ir.go", "syscall"), "driver/ir uses no system integration"},
		{m("internal/modules/ir", "ir.go", "driver/lirc"), "only the adapter file"},
		{m("internal/modules/cec", "cec.go", "driver/ir"), "only the adapter file"},
		{m("internal/app/sim", "cec.go", "driver/cec"), "only a module imports a driver"},
	} {
		got := strings.Join(violations([]goFile{c.file}), "\n")
		if !strings.Contains(got, c.want) {
			t.Errorf("%s %v: %q, want %q", c.file.pkg, c.file.imports, got, c.want)
		}
	}
	two := violations([]goFile{
		m("internal/modules/audio", "pulse_linux.go", "driver/pulse"),
		m("internal/modules/media", "pulse_linux.go", "driver/pulse"),
	})
	if !slices.ContainsFunc(two, func(s string) bool { return strings.Contains(s, "a driver belongs to one module") }) {
		t.Errorf("two owners of a driver: %q", two)
	}
	for _, f := range []goFile{
		m("internal/modules/audio", "pulse_linux.go", "driver/pulse", "internal/core"),
		m("internal/modules/ir", "ir.go", "driver/ir"),
		m("internal/modules/atem/atemtest", "atemtest.go", "internal/modules/atem", "internal/testkit"),
		m("internal/module/modtest", "modtest.go", "internal/module"),
		m("internal/app", "app_linux.go", "internal/modules/audio", "internal/cli"),
		m("internal/app/sim", "ir.go", "driver/ir", "internal/modules/ir"),
		m("look/render/raster", "text.go", "look/render/internal/sfnt", "look/fonts"),
		m("look/render", "render.go", "look/view", "look/theme", "jsfmt"),
	} {
		if v := violations([]goFile{f}); len(v) > 0 {
			t.Errorf("allowed: %q", v)
		}
	}
}
