package harmonyrf

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Node is a dongle in a USB port.
type Node struct {
	Path string // the hidraw node, which takes the reports
	// Console is the serial port for the text commands of the firmware, or
	// "". Only Firmware uses it.
	Console string
}

// find gives the dongles in a tree like /sys, in the order of their node
// numbers. dev is the directory of the device nodes, as "/dev".
func find(sys, dev string) []Node {
	var out []Node
	nodes, _ := filepath.Glob(filepath.Join(sys, "class/hidraw/*/device"))
	ports, _ := filepath.Glob(filepath.Join(sys, "class/tty/ttyACM*/device"))
	byNumber(ports) // the text console comes before the port for large frames
	for _, n := range nodes {
		b, err := os.ReadFile(filepath.Join(n, "uevent"))
		if err != nil || !isDongle(b) {
			continue
		}
		node := Node{Path: filepath.Join(dev, filepath.Base(filepath.Dir(n)))}
		// <USB device>/<interface>/<HID device>, and <USB device>/<interface>
		if hid, err := filepath.EvalSymlinks(n); err == nil {
			for _, p := range ports {
				if at, err := filepath.EvalSymlinks(p); err == nil && filepath.Dir(at) == filepath.Dir(filepath.Dir(hid)) {
					node.Console = filepath.Join(dev, filepath.Base(filepath.Dir(p)))
					break
				}
			}
		}
		out = append(out, node)
	}
	sort.Slice(out, func(i, j int) bool { return number(out[i].Path) < number(out[j].Path) })
	return out
}

func byNumber(paths []string) {
	sort.Slice(paths, func(i, j int) bool { return number(filepath.Dir(paths[i])) < number(filepath.Dir(paths[j])) })
}

// number gives the number at the end of a name, so that hidraw10 comes
// after hidraw9.
func number(name string) int {
	n, _ := strconv.Atoi(name[len(strings.TrimRight(name, "0123456789")):])
	return n
}

// isDongle reads HID_ID=<bus>:<vendor>:<product> (hex) of a uevent file.
func isDongle(uevent []byte) bool {
	for line := range strings.Lines(string(uevent)) {
		id, ok := strings.CutPrefix(strings.TrimSpace(line), "HID_ID=")
		if p := strings.Split(id, ":"); ok && len(p) == 3 {
			vendor, err1 := strconv.ParseUint(p[1], 16, 32)
			product, err2 := strconv.ParseUint(p[2], 16, 32)
			return err1 == nil && err2 == nil && vendor == VendorID && product == ProductID
		}
	}
	return false
}

// firmwareOf reads the answer of the console to "v".
func firmwareOf(answer string) (version string, ok bool) {
	for line := range strings.Lines(answer) {
		if _, v, found := strings.Cut(line, "harmony-ng-rf-dongle "); found && strings.HasSuffix(line, "\n") {
			return strings.TrimSpace(v), true
		}
	}
	return "", false
}
