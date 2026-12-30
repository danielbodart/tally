package pulse

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jfreymuth/pulse/proto"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/retry"
)

// The tests of the programs that record: the rule first, then a fake
// sound server that speaks the protocol.

func source(index uint32, name string, state uint32, monitor bool) *proto.GetSourceInfoReply {
	s := &proto.GetSourceInfoReply{SourceIndex: index, SourceName: name, State: state, MonitorSourceIndex: proto.Undefined}
	if monitor {
		s.MonitorSourceIndex = 7
	}
	return s
}

func output(index, src uint32, id, name string, corked bool) *proto.GetSourceOutputInfoReply {
	props := proto.PropList{}
	if id != "" {
		props["application.id"] = proto.PropListString(id)
	}
	if name != "" {
		props["application.name"] = proto.PropListString(name)
	}
	return &proto.GetSourceOutputInfoReply{SourceOutpuIndex: index, SourceIndex: src, Properties: props, Corked: corked}
}

const (
	running   = 0
	idle      = 1
	suspended = 2
)

func TestRecordingOf(t *testing.T) {
	mic := source(1, "mic", running, false)
	other := source(2, "usb", running, false)
	off := Recording{}
	on := func(app string) Recording { return Recording{On: true, App: app} }
	tests := []struct {
		name    string
		sources []*proto.GetSourceInfoReply
		outputs []*proto.GetSourceOutputInfoReply
		want    Recording
	}{
		{"nothing", nil, nil, off},
		{"a stream and a running source", []*proto.GetSourceInfoReply{mic},
			[]*proto.GetSourceOutputInfoReply{output(5, 1, "", "Firefox", false)}, on("Firefox")},
		{"no stream", []*proto.GetSourceInfoReply{mic}, nil, off},
		{"the source is idle", []*proto.GetSourceInfoReply{source(1, "mic", idle, false)},
			[]*proto.GetSourceOutputInfoReply{output(5, 1, "", "Firefox", false)}, off},
		{"the source is suspended", []*proto.GetSourceInfoReply{source(1, "mic", suspended, false)},
			[]*proto.GetSourceOutputInfoReply{output(5, 1, "", "Firefox", false)}, off},
		{"only a monitor runs", []*proto.GetSourceInfoReply{source(1, "mic", idle, false), source(3, "out.monitor", running, true)},
			[]*proto.GetSourceOutputInfoReply{output(5, 3, "", "OBS", false)}, off},
		// Dan's machine at rest: the monitors of the sinks run, the mics
		// are suspended, and capsper and the loopbacks record.
		{"a running monitor and a suspended mic", []*proto.GetSourceInfoReply{
			source(83, "music.monitor", running, true),
			source(15884, "mic", suspended, false),
			source(16007, "capsper_transcribe.monitor", idle, true),
		}, []*proto.GetSourceOutputInfoReply{
			output(16050, 16007, "", "", false),
			output(17304, 15884, "", "", false),
			output(53, 15884, "", "", true),
		}, off},
		{"the level meters only", []*proto.GetSourceInfoReply{mic}, []*proto.GetSourceOutputInfoReply{
			output(5, 1, "org.PulseAudio.pavucontrol", "pavucontrol", false),
			output(6, 1, "org.gnome.VolumeControl", "Settings", false),
		}, off},
		{"a meter and a program", []*proto.GetSourceInfoReply{mic}, []*proto.GetSourceOutputInfoReply{
			output(5, 1, "org.PulseAudio.pavucontrol", "pavucontrol", false),
			output(6, 1, "com.slack.Slack", "Slack", false),
		}, on("Slack")},
		// GNOME does not tie the running source to the stream.
		{"another source runs", []*proto.GetSourceInfoReply{source(1, "mic", suspended, false), other},
			[]*proto.GetSourceOutputInfoReply{output(5, 1, "", "Zoom", true)}, on("Zoom")},
		{"the default source first", []*proto.GetSourceInfoReply{mic, other}, []*proto.GetSourceOutputInfoReply{
			output(5, 2, "", "OBS", false),
			output(6, 1, "", "Chrome", true),
		}, on("Chrome")},
		{"uncorked first", []*proto.GetSourceInfoReply{mic}, []*proto.GetSourceOutputInfoReply{
			output(5, 1, "", "Chrome", true),
			output(6, 1, "", "Slack", false),
		}, on("Slack")},
		{"the first of equals", []*proto.GetSourceInfoReply{mic}, []*proto.GetSourceOutputInfoReply{
			output(5, 1, "", "Chrome", false),
			output(6, 1, "", "Slack", false),
		}, on("Chrome")},
		{"no name", []*proto.GetSourceInfoReply{mic}, []*proto.GetSourceOutputInfoReply{output(5, 1, "", "", false)}, on("")},
		{"the name as it is", []*proto.GetSourceInfoReply{mic},
			[]*proto.GetSourceOutputInfoReply{output(5, 1, "", " Google Chrome input ", false)}, on("Google Chrome input")},
	}
	for _, tc := range tests {
		if got := recordingOf("mic", tc.sources, tc.outputs, nil, noNames); got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

// noNames knows no portal app id.
func noNames(string) string { return "" }

// client gives a client of the server with the properties given.
func client(index uint32, props map[string]string) *proto.GetClientInfoReply {
	p := proto.PropList{}
	for k, v := range props {
		p[k] = proto.PropListString(v)
	}
	return &proto.GetClientInfoReply{ClientIndex: index, Properties: p}
}

// The name of a sandboxed program comes from the desktop file of its
// portal app id. pipewire-pulse puts the app id on the client.
func TestRecordingPortalAppName(t *testing.T) {
	names := func(id string) string { return map[string]string{"org.gnome.Snapshot": "Camera"}[id] }
	mic := []*proto.GetSourceInfoReply{source(1, "mic", running, false)}
	out := output(5, 1, "", ".snapshot-wrapped", false)
	out.ClientIndex = 40
	snapshot := map[string]string{portalAppID: "org.gnome.Snapshot"}
	for _, tc := range []struct {
		name    string
		clients []*proto.GetClientInfoReply
		want    string
	}{
		{"no client", nil, ".snapshot-wrapped"},
		{"another client", []*proto.GetClientInfoReply{client(41, snapshot)}, ".snapshot-wrapped"},
		{"the client", []*proto.GetClientInfoReply{client(41, map[string]string{portalAppID: "org.example.Other"}),
			client(40, snapshot)}, "Camera"},
		{"no desktop file", []*proto.GetClientInfoReply{client(40, map[string]string{portalAppID: "org.example.Missing"})},
			".snapshot-wrapped"},
	} {
		if got := recordingOf("mic", mic, []*proto.GetSourceOutputInfoReply{out}, tc.clients, names); got.App != tc.want {
			t.Errorf("%s: %+v, want %q", tc.name, got, tc.want)
		}
	}
	// The app id on the stream counts too.
	out.Properties[portalAppID] = proto.PropListString("org.gnome.Snapshot")
	if got := recordingOf("mic", mic, []*proto.GetSourceOutputInfoReply{out}, nil, names); got.App != "Camera" {
		t.Errorf("on the stream: %+v", got)
	}
}

// A native PipeWire program, such as capsper, has its application.name
// only on the client. The stream's own name comes first.
func TestRecordingClientAppName(t *testing.T) {
	mic := []*proto.GetSourceInfoReply{source(1, "mic", running, false)}
	capsper := []*proto.GetClientInfoReply{client(50, map[string]string{"application.name": "capsper"})}
	bare := output(6, 1, "", "", false)
	bare.ClientIndex = 50
	if got := recordingOf("mic", mic, []*proto.GetSourceOutputInfoReply{bare}, capsper, noNames); got.App != "capsper" {
		t.Errorf("client name: %+v", got)
	}
	named := output(6, 1, "", "Firefox", false)
	named.ClientIndex = 50
	if got := recordingOf("mic", mic, []*proto.GetSourceOutputInfoReply{named}, capsper, noNames); got.App != "Firefox" {
		t.Errorf("stream name first: %+v", got)
	}
	// A stream with no client is not the client with index Undefined.
	bare.ClientIndex = proto.Undefined
	none := []*proto.GetClientInfoReply{client(proto.Undefined, map[string]string{"application.name": "capsper"})}
	if got := recordingOf("mic", mic, []*proto.GetSourceOutputInfoReply{bare}, none, noNames); got.App != "" {
		t.Errorf("no client: %+v", got)
	}
}

func TestCountsForRecording(t *testing.T) {
	for f, want := range map[proto.SubscriptionEventType]bool{
		proto.EventSink: false, proto.EventSource: true, proto.EventSinkSinkInput: false,
		proto.EventSinkSourceOutput: true, proto.EventServer: true, proto.EventCard: false, proto.EventClient: false,
	} {
		if got := countsForRecording(f | proto.EventChange); got != want {
			t.Errorf("%v: %v, want %v", f, got, want)
		}
	}
}

// encode writes a value as the protocol's tagged struct, for the fields
// of the version, as the server writes it. It knows the types of the
// replies of the tests.
func encode(b []byte, v reflect.Value, version int) []byte {
	u32 := func(b []byte, n uint32) []byte { return binary.BigEndian.AppendUint32(b, n) }
	props := func(b []byte, p proto.PropList) []byte {
		for k, val := range p {
			b = append(append(append(b, 't'), k...), 0)
			b = u32(append(b, 'L'), uint32(len(val)))
			b = u32(append(b, 'x'), uint32(len(val)))
			b = append(b, val...)
		}
		return append(b, 'N')
	}
	t := v.Type()
	for i := range v.NumField() {
		if tag := string(t.Field(i).Tag); tag != "" {
			if n, err := strconv.Atoi(tag); err == nil && n > version {
				continue
			}
		}
		f := v.Field(i)
		switch x := f.Interface().(type) {
		case string:
			if x == "" {
				b = append(b, 'N')
			} else {
				b = append(append(append(b, 't'), x...), 0)
			}
		case uint32:
			b = u32(append(b, 'L'), x)
		case bool:
			if x {
				b = append(b, '1')
			} else {
				b = append(b, '0')
			}
		case proto.SampleSpec:
			b = u32(append(b, 'a', x.Format, x.Channels), x.Rate)
		case proto.ChannelMap:
			b = append(append(b, 'm', byte(len(x))), x...)
		case proto.ChannelVolumes:
			b = append(b, 'v', byte(len(x)))
			for _, c := range x {
				b = u32(b, uint32(c))
			}
		case proto.Microseconds:
			b = binary.BigEndian.AppendUint64(append(b, 'U'), uint64(x))
		case proto.Volume:
			b = u32(append(b, 'V'), uint32(x))
		case proto.PropList:
			b = props(append(b, 'P'), x)
		case proto.FormatInfo:
			b = props(append(b, 'f', 'B', x.Encoding, 'P'), x.Properties)
		case []proto.FormatInfo:
			b = append(b, 'B', byte(len(x)))
			for _, fi := range x {
				b = props(append(b, 'f', 'B', fi.Encoding, 'P'), fi.Properties)
			}
		default:
			if f.Kind() == reflect.Slice && f.Type().Elem().Kind() == reflect.Struct {
				b = u32(append(b, 'L'), uint32(f.Len()))
				for j := range f.Len() {
					b = encode(b, f.Index(j), version)
				}
				continue
			}
			panic("encode: no type " + f.Type().String())
		}
	}
	return b
}

const fakeVersion = 32

// fakePulse is a sound server for the recording tests. It answers the
// requests of each client, and sends events to all clients.
type fakePulse struct {
	t   *testing.T
	mu  sync.Mutex
	def string
	src []*proto.GetSourceInfoReply
	out []*proto.GetSourceOutputInfoReply
	cli []*proto.GetClientInfoReply
	// conns are the open clients, with the lock of their writes.
	conns   map[net.Conn]*sync.Mutex
	queries int
	accepts int
}

func startPulse(t *testing.T) *fakePulse {
	t.Helper()
	path := filepath.Join(t.TempDir(), "native")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	t.Setenv("PULSE_SERVER", "unix:"+path)
	t.Setenv("PULSE_COOKIE", filepath.Join(t.TempDir(), "none"))
	f := &fakePulse{t: t, def: "mic", conns: map[net.Conn]*sync.Mutex{}}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			f.mu.Lock()
			w := &sync.Mutex{}
			f.conns[conn] = w
			f.accepts++
			f.mu.Unlock()
			go f.serve(conn, w)
		}
	}()
	return f
}

func frame(body []byte) []byte {
	head := make([]byte, 20)
	binary.BigEndian.PutUint32(head[0:], uint32(len(body)))
	binary.BigEndian.PutUint32(head[4:], 0xFFFFFFFF)
	return append(head, body...)
}

func (f *fakePulse) serve(conn net.Conn, w *sync.Mutex) {
	defer func() {
		f.mu.Lock()
		delete(f.conns, conn)
		f.mu.Unlock()
		conn.Close()
	}()
	for {
		head := make([]byte, 20)
		if _, err := io.ReadFull(conn, head); err != nil {
			return
		}
		body := make([]byte, binary.BigEndian.Uint32(head))
		if _, err := io.ReadFull(conn, body); err != nil || len(body) < 10 {
			return
		}
		op, tag := binary.BigEndian.Uint32(body[1:5]), binary.BigEndian.Uint32(body[6:10])
		var reply []byte
		f.mu.Lock()
		switch op {
		case proto.OpAuth:
			reply = tagU32(fakeVersion)
		case proto.OpSetClientName:
			reply = tagU32(7)
		case proto.OpGetServerInfo:
			f.queries++
			reply = encode(nil, reflect.ValueOf(proto.GetServerInfoReply{DefaultSourceName: f.def}), fakeVersion)
		case proto.OpGetSourceInfoList:
			for _, s := range f.src {
				reply = encode(reply, reflect.ValueOf(*s), fakeVersion)
			}
		case proto.OpGetSourceOutputInfoList:
			for _, o := range f.out {
				reply = encode(reply, reflect.ValueOf(*o), fakeVersion)
			}
		case proto.OpGetClientInfoList:
			for _, c := range f.cli {
				reply = encode(reply, reflect.ValueOf(*c), fakeVersion)
			}
		}
		f.mu.Unlock()
		msg := append(append(tagU32(proto.OpReply), tagU32(tag)...), reply...)
		w.Lock()
		_, err := conn.Write(frame(msg))
		w.Unlock()
		if err != nil {
			return
		}
	}
}

// set changes the state and sends an event of the kind to the clients.
func (f *fakePulse) set(e proto.SubscriptionEventType, change func()) {
	f.mu.Lock()
	change()
	conns := make(map[net.Conn]*sync.Mutex, len(f.conns))
	for c, w := range f.conns {
		conns[c] = w
	}
	f.mu.Unlock()
	body := append(append(tagU32(proto.OpSubscribeEvent), tagU32(0xFFFFFFFF)...), tagU32(uint32(e))...)
	body = append(body, tagU32(5)...)
	for c, w := range conns {
		w.Lock()
		_, _ = c.Write(frame(body))
		w.Unlock()
	}
}

// drop closes the connections of the clients.
func (f *fakePulse) drop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for c := range f.conns {
		c.Close()
	}
}

func (f *fakePulse) count() (queries, accepts int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.queries, f.accepts
}

func nextRec(t *testing.T, ch <-chan Recording) Recording {
	t.Helper()
	select {
	case s, ok := <-ch:
		if !ok {
			t.Fatal("closed")
		}
		return s
	case <-time.After(10 * time.Second):
		t.Fatal("no value")
	}
	return Recording{}
}

func TestRecordersFollowTheServer(t *testing.T) {
	f := startPulse(t)
	clk := clock.NewFake(t0)
	l := &logs{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	apps := t.TempDir()
	if err := os.WriteFile(filepath.Join(apps, "org.gnome.Snapshot.desktop"), []byte("[Desktop Entry]\nName=Camera\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ch := Recorders{Log: l.log, Clock: clk, apps: []string{apps}}.Changes(ctx)
	if got := nextRec(t, ch); got != (Recording{}) {
		t.Fatalf("at the start: %+v", got)
	}
	waitFor(t, func() bool { q, _ := f.count(); return q == 1 })

	// Firefox starts to record.
	f.set(proto.EventSinkSourceOutput|proto.EventNew, func() {
		f.src = []*proto.GetSourceInfoReply{source(1, "mic", running, false)}
		f.out = []*proto.GetSourceOutputInfoReply{output(5, 1, "", "Firefox", false)}
	})
	if got := nextRec(t, ch); got != (Recording{On: true, App: "Firefox"}) {
		t.Fatalf("Firefox records: %+v", got)
	}
	// The source goes idle: GNOME hides the indicator.
	f.set(proto.EventSource|proto.EventChange, func() { f.src[0].State = idle })
	if got := nextRec(t, ch); got != (Recording{}) {
		t.Fatalf("the source is idle: %+v", got)
	}
	// An event that does not count reads nothing: the state changes,
	// but only the next event that counts reads it.
	q, _ := f.count()
	f.set(proto.EventSink|proto.EventChange, func() { f.src[0].State = running })
	f.set(proto.EventServer|proto.EventChange, func() {})
	if got := nextRec(t, ch); !got.On {
		t.Fatalf("the source runs again: %+v", got)
	}
	if n, _ := f.count(); n != q+1 {
		t.Errorf("%d reads after two events, want 1", n-q)
	}

	// The server goes: not recording, and a connect again after 1 s.
	f.drop()
	if got := nextRec(t, ch); got != (Recording{}) {
		t.Fatalf("the server went: %+v", got)
	}
	waitFor(t, func() bool { return clk.Pending() == 1 })
	clk.Advance(retry.First)
	if got := nextRec(t, ch); got != (Recording{On: true, App: "Firefox"}) {
		t.Fatalf("after the connect: %+v", got)
	}
	if _, a := f.count(); a != 2 {
		t.Errorf("%d connects, want 2", a)
	}
	// GNOME Camera records: its client has the portal app id.
	f.set(proto.EventSinkSourceOutput|proto.EventChange, func() {
		snapshot := output(6, 1, "", ".snapshot-wrapped", false)
		snapshot.ClientIndex = 40
		f.out = []*proto.GetSourceOutputInfoReply{snapshot}
		f.cli = []*proto.GetClientInfoReply{client(40, map[string]string{portalAppID: "org.gnome.Snapshot"})}
	})
	if got := nextRec(t, ch); got != (Recording{On: true, App: "Camera"}) {
		t.Fatalf("GNOME Camera records: %+v", got)
	}
	want := "pulse: cannot follow the programs that record: the sound server went"
	if got := l.get(); len(got) != 1 || got[0] != want {
		t.Errorf("logs %q, want %q", got, want)
	}
	cancel()
	for range ch {
	}
}

func TestRecordersWithNoServer(t *testing.T) {
	t.Setenv("PULSE_SERVER", "unix:"+t.TempDir()+"/none")
	clk := clock.NewFake(t0)
	l := &logs{}
	ctx, cancel := context.WithCancel(context.Background())
	ch := Recorders{Log: l.log, Clock: clk}.Changes(ctx)
	if got := nextRec(t, ch); got != (Recording{}) {
		t.Fatalf("%+v", got)
	}
	waitFor(t, func() bool { return len(l.get()) == 1 })
	cancel()
	for range ch {
	}
}
