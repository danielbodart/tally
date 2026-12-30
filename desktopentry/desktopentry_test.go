package desktopentry

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLookup(t *testing.T) {
	home, system := t.TempDir(), t.TempDir()
	dirs := []string{home, system}
	write(t, system, "org.gnome.Snapshot.desktop", "# A comment\n[Desktop Entry]\nName[de]=Kamera\nName = Camera\nExec=snapshot\n")
	write(t, home, "org.example.Mine.desktop", "[Desktop Entry]\nName=Mine\n")
	write(t, system, "org.example.Mine.desktop", "[Desktop Entry]\nName=System\n")
	write(t, home, "org.example.NoName.desktop", "[Desktop Entry]\nExec=x\n")
	write(t, system, "org.example.NoName.desktop", "[Desktop Entry]\nName=Second\n")
	write(t, system, "org.example.Action.desktop", "[Desktop Action new]\nName=New Window\n[Desktop Entry]\nName=Action\n")
	write(t, system, "org.example.Other.desktop", "[Desktop Entry]\nExec=x\n[Desktop Action new]\nName=New Window\n")
	write(t, system, "org.example.Escape.desktop", "[Desktop Entry]\nName=A\\sB\n")
	for id, want := range map[string]string{
		"org.gnome.Snapshot":  "Camera",
		"org.example.Mine":    "Mine",
		"org.example.NoName":  "Second",
		"org.example.Action":  "Action",
		"org.example.Other":   "",
		"org.example.Escape":  "A B",
		"org.example.Missing": "",
		"":                    "",
		"../x":                "",
		"..":                  "",
	} {
		if got := Lookup(dirs, id); got != want {
			t.Errorf("%q: %q, want %q", id, got, want)
		}
	}
}

// Names keeps a name that it found, but not a miss.
func TestNamesKeepsHits(t *testing.T) {
	dir := t.TempDir()
	n := New([]string{dir})
	if got := n.Of("org.example.Late"); got != "" {
		t.Errorf("before install: %q", got)
	}
	write(t, dir, "org.example.Late.desktop", "[Desktop Entry]\nName=Late\n")
	if got := n.Of("org.example.Late"); got != "Late" {
		t.Errorf("after install: %q", got)
	}
	if err := os.Remove(filepath.Join(dir, "org.example.Late.desktop")); err != nil {
		t.Fatal(err)
	}
	if got := n.Of("org.example.Late"); got != "Late" {
		t.Errorf("kept: %q", got)
	}
}

func TestDirs(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_DATA_DIRS", "")
	want := []string{"/home/u/.local/share/applications", "/usr/local/share/applications", "/usr/share/applications"}
	if got := Dirs(); !slices.Equal(got, want) {
		t.Errorf("defaults %q, want %q", got, want)
	}
	t.Setenv("XDG_DATA_HOME", "/data")
	t.Setenv("XDG_DATA_DIRS", "/a:relative:/run/current-system/sw/share")
	want = []string{"/data/applications", "/a/applications", "/run/current-system/sw/share/applications"}
	if got := Dirs(); !slices.Equal(got, want) {
		t.Errorf("set %q, want %q", got, want)
	}
}
