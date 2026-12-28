package arctis

import (
	"bufio"
	"bytes"
	"io/fs"
	"sort"
	"strconv"
	"strings"
)

// The USB IDs of the dongle.
const (
	vendorID  = 0x1038
	productID = 0x226d
)

// find gives the device nodes of interface 3 (commands) and interface 5
// (events) of a dongle, in a tree like /sys/class/hidraw: one directory
// per node, each with device/uevent. dev is the directory of the device
// nodes, as "/dev". Both nodes come from the same USB device. If there
// are more dongles, it gives the one with the lowest node number.
func find(sys fs.FS, dev string) (cmd, ev string, ok bool) {
	entries, err := fs.ReadDir(sys, ".")
	if err != nil {
		return "", "", false
	}
	type node struct {
		name, device, iface string
	}
	var nodes []node
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "hidraw") {
			continue
		}
		b, err := fs.ReadFile(sys, name+"/device/uevent")
		if err != nil {
			continue
		}
		phys, ok := parseUevent(b)
		if !ok {
			continue
		}
		device, iface, found := strings.Cut(phys, "/input")
		if !found {
			continue
		}
		nodes = append(nodes, node{name, device, iface})
	}
	sort.Slice(nodes, func(i, j int) bool { return number(nodes[i].name) < number(nodes[j].name) })
	for _, c := range nodes {
		if c.iface != "3" {
			continue
		}
		for _, e := range nodes {
			if e.iface == "5" && e.device == c.device {
				return dev + "/" + c.name, dev + "/" + e.name, true
			}
		}
	}
	return "", "", false
}

// parseUevent gives HID_PHYS of a uevent file with
// HID_ID=<bus>:<vendor>:<product> (hex) of the dongle.
func parseUevent(b []byte) (phys string, ok bool) {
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
				return "", false
			}
			v, err1 := strconv.ParseUint(parts[1], 16, 32)
			p, err2 := strconv.ParseUint(parts[2], 16, 32)
			ok = err1 == nil && err2 == nil && v == vendorID && p == productID
		case "HID_PHYS":
			phys = value
		}
	}
	return phys, ok && phys != ""
}

// number gives N of "hidrawN", so that hidraw10 comes after hidraw9.
func number(name string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(name, "hidraw"))
	if err != nil {
		return -1
	}
	return n
}
