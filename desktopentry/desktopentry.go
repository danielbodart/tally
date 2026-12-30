// Package desktopentry gives the name of an application from its
// desktop entry. A sandboxed program tells PipeWire its app id through
// the portal, for example org.gnome.Snapshot. The file <app id>.desktop
// then gives the name that the desktop shows, for example Camera. The
// package reads the Name key of the [Desktop Entry] group. It does not
// read the localized Name[xx] keys.
package desktopentry

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Dirs gives the directories that hold the desktop files, in the order
// of the XDG Base Directory spec: $XDG_DATA_HOME (default
// ~/.local/share), then each of $XDG_DATA_DIRS (default
// /usr/local/share:/usr/share). Each is followed by /applications. It
// skips a directory that is not absolute, as the spec tells.
func Dirs() []string {
	var data []string
	if h := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(h) {
		data = append(data, h)
	} else if home, err := os.UserHomeDir(); err == nil {
		data = append(data, filepath.Join(home, ".local", "share"))
	}
	ds := os.Getenv("XDG_DATA_DIRS")
	if ds == "" {
		ds = "/usr/local/share:/usr/share"
	}
	for _, d := range filepath.SplitList(ds) {
		if filepath.IsAbs(d) {
			data = append(data, d)
		}
	}
	dirs := make([]string, len(data))
	for i, d := range data {
		dirs[i] = filepath.Join(d, "applications")
	}
	return dirs
}

// Lookup gives the Name of <appID>.desktop in the first of dirs that
// has it with a Name. It gives "" when no file has one, or when appID
// is not a file name.
func Lookup(dirs []string, appID string) string {
	if appID == "" || appID == "." || appID == ".." || strings.ContainsAny(appID, "/\x00") {
		return ""
	}
	for _, d := range dirs {
		if n := nameOf(filepath.Join(d, appID+".desktop")); n != "" {
			return n
		}
	}
	return ""
}

// nameOf reads the Name key of the [Desktop Entry] group of a file.
func nameOf(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	in := false
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		if line[0] == '[' {
			in = line == "[Desktop Entry]"
			continue
		}
		if !in {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(k) == "Name" {
			return unescape(strings.TrimSpace(v))
		}
	}
	return ""
}

// unescape applies the escapes of the spec: \s, \n, \t, \r and \\.
func unescape(v string) string {
	if !strings.Contains(v, `\`) {
		return v
	}
	return strings.NewReplacer(`\s`, " ", `\n`, "\n", `\t`, "\t", `\r`, "\r", `\\`, `\`).Replace(v)
}

// Names keeps the names that it finds, so it reads each file once. It
// does not keep a miss, so a program that the user installs later gets
// its name. It is safe for use by more than one goroutine.
type Names struct {
	dirs  []string
	mu    sync.Mutex
	found map[string]string
}

// New gives Names that look in dirs. Give it Dirs() for the system's
// directories.
func New(dirs []string) *Names {
	return &Names{dirs: dirs, found: map[string]string{}}
}

// Of gives the name of an app id, or "".
func (n *Names) Of(appID string) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	if name, ok := n.found[appID]; ok {
		return name
	}
	name := Lookup(n.dirs, appID)
	if name != "" {
		n.found[appID] = name
	}
	return name
}
