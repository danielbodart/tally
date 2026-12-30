// Package camuse tells when a program uses a camera, on Linux. It looks
// in two places, because a program can reach a camera in two ways:
//
//   - Over PipeWire: the program links to the camera's Video/Source
//     node. The package follows the PipeWire graph with `pw-dump
//     --monitor`, so it gets an event at each change and does not poll.
//     A sandboxed program has a portal app id on its node or client,
//     for example org.gnome.Snapshot. Then the name is the Name of its
//     desktop file, for example Camera (see package desktopentry). Else
//     the name is the application.name of the program's node or client.
//   - Over V4L2: the program opens /dev/videoN itself, as Chrome and
//     Zoom do. The package scans /proc/*/fd of the user's own processes
//     every 2 s for a link to the camera's nodes. PipeWire and
//     WirePlumber open the device for their node; they do not count. The
//     name is the program's comm. The scan runs only while the camera is
//     there: a camera that is off has no /dev/videoN.
package camuse

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/desktopentry"
	"github.com/danielbodart/tally/retry"
)

// pollEvery is the period of the V4L2 scan.
const pollEvery = 2 * time.Second

// sessionDaemons are the programs that open the camera for PipeWire.
// Their use is the use of a PipeWire client, which the graph tells.
var sessionDaemons = []string{"pipewire", "wireplumber", "pipewire-media-session"}

// Cameras follows the programs that use a camera. The zero Cameras is
// ready.
type Cameras struct {
	// Log writes one line to the log.
	Log func(string)
	// Clock times the scans and the waits before pw-dump starts again.
	// Nil is the system clock.
	Clock clock.Clock
	// sys, proc are the roots of /sys/class/video4linux and /proc, for
	// tests. "" is the system's.
	sys, proc string
	// pwDump follows the PipeWire graph. Nil is pw-dump --monitor.
	pwDump []string
	// apps are the directories of the desktop files, for tests. Nil is
	// desktopentry.Dirs().
	apps []string
}

// Changes follows the camera whose V4L2 name holds device (in any case).
// pw-dump starts again when it ends, after 1 s, doubling to 30 s. If it
// is not there, only the V4L2 scan runs.
func (c *Cameras) Changes(ctx context.Context, device string) <-chan Use {
	out := make(chan Use, 1)
	log := c.Log
	if log == nil {
		log = func(string) {}
	}
	clk := c.Clock
	if clk == nil {
		clk = clock.Real()
	}
	sys, proc := c.sys, c.proc
	if sys == "" {
		sys = "/sys/class/video4linux"
	}
	if proc == "" {
		proc = "/proc"
	}
	pwdump := c.pwDump
	if pwdump == nil {
		pwdump = []string{"pw-dump", "--monitor", "--no-colors"}
	}
	apps := c.apps
	if apps == nil {
		apps = desktopentry.Dirs()
	}
	names := desktopentry.New(apps).Of

	var (
		mu       sync.Mutex
		pw, v4l2 Use
		last     Use
		sent     bool
		closing  sync.WaitGroup
	)
	// tell sends the use when it changed. Under mu, one sender at a time,
	// so after the drain there is room.
	tell := func() {
		u := combine(pw, v4l2)
		if sent && u == last {
			return
		}
		select {
		case <-out:
		default:
		}
		out <- u
		last, sent = u, true
	}
	set := func(dst *Use, u Use) {
		mu.Lock()
		defer mu.Unlock()
		*dst = u
		tell()
	}
	closing.Add(2)
	go func() {
		defer closing.Done()
		retry.Loop(ctx, clk, func() bool {
			err := followGraph(ctx, pwdump, device, names, func(u Use) { set(&pw, u) })
			set(&pw, Use{})
			if ctx.Err() != nil {
				return false
			}
			if errors.Is(err, exec.ErrNotFound) {
				log("camera: " + pwdump[0] + " is not on the PATH; tally sees only the programs that open the V4L2 device")
				return false
			}
			log("camera: cannot follow the PipeWire graph: " + err.Error())
			return true
		})
	}()
	go func() {
		defer closing.Done()
		uid := os.Getuid()
		for {
			u := Use{}
			if devs := devices(sys, device); len(devs) > 0 {
				u = scanProc(proc, devs, uid)
			}
			set(&v4l2, u)
			if !clock.Sleep(ctx, clk, pollEvery) {
				return
			}
		}
	}()
	go func() {
		closing.Wait()
		close(out)
	}()
	return out
}

// combine gives the use of the camera from both places: on if either is
// on, with the name from PipeWire first.
func combine(pw, v4l2 Use) Use {
	u := Use{On: pw.On || v4l2.On}
	if pw.On {
		u.App = pw.App
	}
	if u.App == "" && v4l2.On {
		u.App = v4l2.App
	}
	return u
}

// matches tells if a name holds device, in any case.
func matches(name, device string) bool {
	return device != "" && strings.Contains(strings.ToLower(name), strings.ToLower(device))
}

// devices gives the device nodes ("/dev/videoN") whose V4L2 name, in
// sys/videoN/name, holds device. A camera has more than one node.
func devices(sys, device string) []string {
	entries, err := os.ReadDir(sys)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		name, err := os.ReadFile(filepath.Join(sys, e.Name(), "name"))
		if err == nil && matches(string(name), device) {
			out = append(out, "/dev/"+e.Name())
		}
	}
	return out
}

// scanProc finds a process of the user uid that has one of the device
// nodes open: a link in proc/<pid>/fd. The session daemons do not count.
// The name is the process's comm. Of more than one, the lowest pid wins.
func scanProc(proc string, devs []string, uid int) Use {
	entries, err := os.ReadDir(proc)
	if err != nil {
		return Use{}
	}
	var pids []int
	for _, e := range entries {
		if pid, err := strconv.Atoi(e.Name()); err == nil && pid > 0 {
			pids = append(pids, pid)
		}
	}
	sort.Ints(pids)
	for _, pid := range pids {
		dir := filepath.Join(proc, strconv.Itoa(pid))
		if fi, err := os.Stat(dir); err != nil || !ownedBy(fi, uid) {
			continue
		}
		if !opens(filepath.Join(dir, "fd"), devs) {
			continue
		}
		comm, _ := os.ReadFile(filepath.Join(dir, "comm"))
		name := strings.TrimSpace(string(comm))
		if contains(sessionDaemons, name) {
			continue
		}
		return Use{On: true, App: name}
	}
	return Use{}
}

func ownedBy(fi os.FileInfo, uid int) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == uid
}

// opens tells if a fd directory has a link to one of devs.
func opens(fd string, devs []string) bool {
	entries, err := os.ReadDir(fd)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if target, err := os.Readlink(filepath.Join(fd, e.Name())); err == nil && contains(devs, target) {
			return true
		}
	}
	return false
}

func contains(l []string, s string) bool {
	for _, v := range l {
		if v == s {
			return true
		}
	}
	return false
}

// followGraph runs pw-dump and tells the use of the camera at the start
// and at each change of it, until pw-dump ends (the error) or ctx ends.
// names gives the name of a portal app id: see graph.Use.
func followGraph(ctx context.Context, argv []string, device string, names func(appID string) string, tell func(Use)) error {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	g := graph{}
	var last Use
	first := true
	err = g.Follow(bufio.NewReader(stdout), func() {
		if u := g.Use(device, names); first || u != last {
			tell(u)
			last, first = u, false
		}
	})
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if err == nil || errors.Is(err, io.EOF) {
		err = errors.New(argv[0] + " ended")
	}
	return err
}

// graph is the PipeWire graph as pw-dump gives it: the objects by id.
type graph map[int]*object

// object is one object of the graph, with the fields that the package
// reads.
type object struct {
	Type  string
	State string
	Props map[string]any
	// Out and In are the nodes of a link.
	Out, In int
}

// Follow reads the JSON arrays of pw-dump from r, one after the other,
// and puts each into the graph. It calls changed after each array. It
// ends at the end of r or at an error.
func (g graph) Follow(r io.Reader, changed func()) error {
	dec := json.NewDecoder(r)
	for {
		var objs []json.RawMessage
		if err := dec.Decode(&objs); err != nil {
			return err
		}
		for _, o := range objs {
			g.Put(o)
		}
		changed()
	}
}

// Put puts one object of pw-dump into the graph. An object with "info":
// null is gone. A change of an object gives only some of its fields; the
// others stay.
func (g graph) Put(raw json.RawMessage) {
	var o struct {
		ID   int                        `json:"id"`
		Type string                     `json:"type"`
		Info map[string]json.RawMessage `json:"info"`
	}
	if json.Unmarshal(raw, &o) != nil {
		return
	}
	if o.Info == nil {
		delete(g, o.ID)
		return
	}
	obj := g[o.ID]
	if obj == nil {
		obj = &object{}
		g[o.ID] = obj
	}
	if o.Type != "" {
		obj.Type = o.Type
	}
	if v, ok := o.Info["state"]; ok {
		var s string
		if json.Unmarshal(v, &s) == nil {
			obj.State = s
		}
	}
	if v, ok := o.Info["props"]; ok {
		var p map[string]any
		if json.Unmarshal(v, &p) == nil {
			obj.Props = p
		}
	}
	for key, dst := range map[string]*int{"output-node-id": &obj.Out, "input-node-id": &obj.In} {
		if v, ok := o.Info[key]; ok {
			_ = json.Unmarshal(v, dst)
		}
	}
}

func (o *object) prop(key string) string {
	if o == nil {
		return ""
	}
	switch v := o.Props[key].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

// Use gives the use of the camera whose node names hold device: its
// Video/Source node runs, or a link takes its video. The name is the
// name of the node at the other end of a link: see appOf. names gives
// the name of a portal app id, or "".
func (g graph) Use(device string, names func(appID string) string) Use {
	var u Use
	ids := make([]int, 0, len(g))
	for id := range g {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		n := g[id]
		if !strings.HasSuffix(n.Type, ":Node") || n.prop("media.class") != "Video/Source" {
			continue
		}
		if !matches(n.prop("api.v4l2.cap.card"), device) && !matches(n.prop("node.description"), device) &&
			!matches(n.prop("node.nick"), device) {
			continue
		}
		if n.State == "running" {
			u.On = true
		}
		for _, lid := range ids {
			l := g[lid]
			if !strings.HasSuffix(l.Type, ":Link") || l.Out != id {
				continue
			}
			if l.State == "active" {
				u.On = true
			}
			if u.App == "" {
				u.App = g.appOf(l.In, names)
			}
		}
	}
	if !u.On {
		u.App = ""
	}
	return u
}

// portalAppID is the key of the app id that the portal gives a
// sandboxed program.
const portalAppID = "pipewire.access.portal.app_id"

// appOf gives the name of the program of a node. The order is: the
// name of the portal app id of the node, then of its client; the
// application.name of the node, then of its client; the node's
// description or name.
func (g graph) appOf(id int, names func(appID string) string) string {
	n := g[id]
	if n == nil {
		return ""
	}
	var c *object
	if cid, err := strconv.Atoi(n.prop("client.id")); err == nil {
		c = g[cid]
	}
	for _, o := range []*object{n, c} {
		if p := o.prop(portalAppID); p != "" {
			if a := names(p); a != "" {
				return a
			}
		}
	}
	for _, o := range []*object{n, c} {
		if a := o.prop("application.name"); a != "" {
			return a
		}
	}
	if d := n.prop("node.description"); d != "" {
		return d
	}
	return n.prop("node.name")
}
