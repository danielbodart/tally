package streamdeck

import (
	"bufio"
	"bytes"
	"io/fs"
	"sort"
	"strconv"
	"strings"
)

// listHidraw finds the Elgato decks in a tree like /sys/class/hidraw:
// one directory per node, each with device/uevent. dev is the directory
// of the device nodes, as "/dev". It gives known models only, sorted by
// node number. A node that it cannot read is not given.
func listHidraw(sys fs.FS, dev string) ([]Info, error) {
	entries, err := fs.ReadDir(sys, ".")
	if err != nil {
		return nil, err
	}
	var out []Info
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "hidraw") {
			continue
		}
		b, err := fs.ReadFile(sys, name+"/device/uevent")
		if err != nil {
			continue
		}
		vendor, product, serial, ok := parseUevent(b)
		if !ok {
			continue
		}
		m, ok := ModelByUSB(vendor, product)
		if !ok {
			continue
		}
		out = append(out, Info{Model: m, Path: dev + "/" + name, Serial: serial})
	}
	sort.SliceStable(out, func(i, j int) bool { return nodeNumber(out[i].Path) < nodeNumber(out[j].Path) })
	return out, nil
}

// parseUevent reads HID_ID=<bus>:<vendor>:<product> (hex) and HID_UNIQ
// (the serial) from the uevent file of a HID device.
func parseUevent(b []byte) (vendor, product uint16, serial string, ok bool) {
	s := bufio.NewScanner(bytes.NewReader(b))
	for s.Scan() {
		key, value, found := strings.Cut(s.Text(), "=")
		if !found {
			continue
		}
		switch key {
		case "HID_ID":
			parts := strings.Split(value, ":")
			if len(parts) != 3 {
				return 0, 0, "", false
			}
			v, err1 := strconv.ParseUint(parts[1], 16, 32)
			p, err2 := strconv.ParseUint(parts[2], 16, 32)
			if err1 != nil || err2 != nil || v > 0xffff || p > 0xffff {
				return 0, 0, "", false
			}
			vendor, product, ok = uint16(v), uint16(p), true
		case "HID_UNIQ":
			serial = value
		}
	}
	return vendor, product, serial, ok
}

// nodeNumber gives N of ".../hidrawN", so that hidraw10 comes after
// hidraw9.
func nodeNumber(path string) int {
	i := strings.LastIndex(path, "hidraw")
	if i < 0 {
		return -1
	}
	n, err := strconv.Atoi(path[i+len("hidraw"):])
	if err != nil {
		return -1
	}
	return n
}
