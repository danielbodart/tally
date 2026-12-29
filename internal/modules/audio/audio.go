// Package audio is the audio module: the sound server. It gives:
//
//   - the topic "audio": a sink, a source, a card or the server is new,
//     changes or goes. Fires in a burst merge.
//   - the source "audio.recording": "on" while a program records from
//     an input, else "off". The field "app" is the name of the program,
//     when it has one.
//   - the source "audio.needs": its args are pairs of a default input
//     and an input that must be there while it is the default. The
//     state is "missing", with the field "input", while the input is
//     not there, else "ok". While the inputs are not known, it is the
//     default state.
//   - the actions "audio.mute-input" and "audio.unmute-input": the mute
//     of the default input.
//
// Its section "audio" names keys by id. "recording" is a list of keys
// that tell which program records while they show their "live" state.
// "needs" maps a key to the inputs that it needs: while one is not
// there, the key shows NO MIC.
//
// The driver is Options.Server: on Linux, PulseAudio (see Linux).
package audio

import (
	"context"
	"sort"
	"strconv"

	"github.com/danielbodart/tally/internal/core"
	"github.com/danielbodart/tally/internal/jsonx"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/state"
	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
)

// The names of the module.
const (
	Name            = "audio"
	Topic           = "audio"
	RecordingSource = "audio.recording"
	NeedsSource     = "audio.needs"
	MuteInput       = "audio.mute-input"
	UnmuteInput     = "audio.unmute-input"
)

// Recording tells if a program records from an input.
type Recording struct {
	// On tells that a program records.
	On bool
	// App is the name of the program, or "" when it has none.
	App string
}

// Inputs is the inputs of the sound server.
type Inputs struct {
	// Known tells that there is a connection to the server. When it is
	// false, the other fields are empty.
	Known bool
	// Default is the name of the default input.
	Default string
	// Names are the names of all inputs.
	Names []string
}

// Has tells if an input with this name is there.
func (in Inputs) Has(name string) bool {
	for _, n := range in.Names {
		if n == name {
			return true
		}
	}
	return false
}

// Equal tells if two states are the same.
func (in Inputs) Equal(o Inputs) bool {
	if in.Known != o.Known || in.Default != o.Default || len(in.Names) != len(o.Names) {
		return false
	}
	for i := range in.Names {
		if in.Names[i] != o.Names[i] {
			return false
		}
	}
	return true
}

// Server is the driver: one sound server. The watches return at once.
// They call their function from any goroutine, until ctx ends.
type Server interface {
	// Changes calls changed when a sink, a source, a card or the server
	// is new, changes or goes, and once at each (re)connect.
	Changes(ctx context.Context, changed func())
	// Recording calls tell with the state at the start and at each
	// change. While there is no connection, the state is the zero
	// Recording.
	Recording(ctx context.Context, tell func(Recording))
	// Inputs calls tell with the inputs at the start and at each change.
	// While there is no connection, they are the zero Inputs.
	Inputs(ctx context.Context, tell func(Inputs))
	// SetInputMute mutes or unmutes the default input.
	SetInputMute(ctx context.Context, muted bool) error
}

// Options are the drivers. A nil Server gives no events, no recording
// and no inputs, and the actions fail.
type Options struct {
	Server Server
}

// Section is the parsed "audio" section.
type Section struct {
	// Slots are the keys that the section names, in the order of the
	// config.
	Slots []Slot
}

// Slot is what one key shows of the audio.
type Slot struct {
	ID string
	// Recording: while the key shows its "live" state, it tells which
	// program records.
	Recording bool
	// Needs are the inputs that the key needs, in the order of the
	// config.
	Needs []Need
}

// Need is an input that must be there while another input is the
// default.
type Need struct {
	Default, Input string
}

// New gives the audio module.
func New(o Options) module.Module {
	off, _ := theme.IconOf("mic-off")
	return &mod{o: o, micOff: &off}
}

type mod struct {
	o Options
	// micOff is the icon of NO MIC: one pointer, so equal faces compare
	// equal.
	micOff *theme.Icon
}

func (*mod) Name() string { return Name }

// Provides gives the mute actions only with a sound server: on a system
// without one, there is nothing to mute, and the headset logic logs that
// once and does nothing.
func (m *mod) Provides() module.Provides {
	p := module.Provides{Sources: []string{RecordingSource, NeedsSource}, Topics: []string{Topic}}
	if m.o.Server != nil {
		p.Actions = []string{MuteInput, UnmuteInput}
	}
	return p
}

// Moved are the old key fields of the module, and where they went.
var Moved = map[string]string{
	"key.recording": `"recording": [<the key's id>] in the "audio" section`,
	"key.needs":     `"needs": {<the key's id>: {...}} in the "audio" section`,
}

func (*mod) Section() module.Section {
	return module.Section{Key: Name, Check: check, Moved: Moved}
}

// check reads the "audio" section:
//
//	{"recording": [id...], "needs": {id: {default input: input}}}
func check(o *jsonx.Object, env module.CheckEnv) (_ any, err error) {
	defer jsonx.Catch(&err)
	const path = "config.audio"
	o = jsonx.Obj(o, path, "recording", "needs")
	var sec Section
	at := map[string]int{}
	slot := func(id, p string) *Slot {
		if !env.HasKey(id) {
			jsonx.Fail(p, `"`+id+`" is not the id of a key`)
		}
		i, ok := at[id]
		if !ok {
			i = len(sec.Slots)
			at[id] = i
			sec.Slots = append(sec.Slots, Slot{ID: id})
		}
		return &sec.Slots[i]
	}
	if v := o.Get("recording"); jsonx.Defined(v) {
		p := path + ".recording"
		l, ok := v.([]any)
		if !ok {
			jsonx.Fail(p, `must be a list of key ids, such as ["mic"]`)
		}
		for i, v := range l {
			ip := p + "[" + strconv.Itoa(i) + "]"
			s := slot(jsonx.Str(v, ip), ip)
			if s.Recording {
				jsonx.Fail(ip, `"`+s.ID+`" is in the list more than once`)
			}
			s.Recording = true
		}
	}
	if v := o.Get("needs"); jsonx.Defined(v) {
		p := path + ".needs"
		n, ok := v.(*jsonx.Object)
		if !ok {
			jsonx.Fail(p, "must be an object from a key id to its needs")
		}
		for _, id := range n.Keys() {
			s := slot(id, p+"."+id)
			s.Needs = needs(n.Get(id), p+"."+id)
		}
	}
	return sec, nil
}

// needs reads the needs of one key: from the name of a default input
// to the name of the input that must be there.
func needs(v any, path string) []Need {
	o, ok := v.(*jsonx.Object)
	if !ok {
		jsonx.Fail(path, "must be an object from the name of a default input to the name of the input that must be there")
	}
	out := make([]Need, 0, o.Len())
	for _, k := range o.Keys() {
		if k == "" {
			jsonx.Fail(path, "has an empty input name")
		}
		n := jsonx.Str(o.Get(k), path+"."+k)
		if n == "" {
			jsonx.Fail(path+"."+k, "must be the name of an input")
		}
		out = append(out, Need{Default: k, Input: n})
	}
	return out
}

// NeedsRef gives the ref of the needs source of a list of needs.
func NeedsRef(ns []Need) core.SourceRef {
	args := make([]string, 0, 2*len(ns))
	for _, n := range ns {
		args = append(args, n.Default, n.Input)
	}
	return core.SourceRef{Name: NeedsSource, Args: args}
}

// recordingRef is the ref of the recording source.
var recordingRef = core.SourceRef{Name: RecordingSource}

func (m *mod) Mount(h module.Host, parsed any) func() {
	ctx, cancel := context.WithCancel(context.Background())
	a := &server{h: h, srv: m.o.Server, ctx: ctx, recs: map[int]func(state.State){}, needs: map[int]*needsHandle{}}
	h.Source(RecordingSource, recordingSource{a})
	h.Source(NeedsSource, needsSource{a})
	if m.o.Server != nil {
		h.Action(MuteInput, muteAction{m.o.Server, true})
		h.Action(UnmuteInput, muteAction{m.o.Server, false})
	}
	fire := h.Topic(Topic)
	if a.srv != nil {
		a.srv.Changes(ctx, fire)
	}
	sec, _ := parsed.(Section)
	for _, s := range sec.Slots {
		m.mountSlot(h, s)
	}
	return cancel
}

// mountSlot gives the overlay of a key, and logs when its input goes
// and comes back.
func (m *mod) mountSlot(h module.Host, s Slot) {
	var follows []core.SourceRef
	need := NeedsRef(s.Needs)
	if len(s.Needs) > 0 {
		follows = append(follows, need)
		missing := false
		h.Watch(need, func(st state.State) {
			now := st.Name == "missing"
			switch {
			case now && !missing:
				h.Log(s.ID + ": the input " + st.Values["input"] + " is not there; the key shows NO MIC")
			case !now && missing:
				h.Log(s.ID + ": no input is missing; the key shows its status")
			}
			missing = now
		})
	}
	if s.Recording {
		follows = append(follows, recordingRef)
	}
	h.Overlay(s.ID, module.Overlay{Follows: follows, Key: func(f view.Face, c module.Ctx) view.Face {
		if len(s.Needs) > 0 {
			if st, ok := c.Get(need); ok && st.Name == "missing" {
				return m.noMic(f)
			}
		}
		if s.Recording && c.Selected == "live" {
			st, _ := c.Get(recordingRef)
			return RecordingFace(f, st)
		}
		return f
	}})
}

// noMic is the face of a key whose input is not there: dim, with the
// crossed-out mic and the words NO MIC. A program that records does not
// change it.
func (m *mod) noMic(f view.Face) view.Face {
	f.Tone, f.Icon, f.Sub, f.Blink = "dim", m.micOff, "No mic", false
	return f
}

// RecordingFace is the face of a live key with the state of the
// recording source: green with the name of the program (LIVE when there
// is no name, or when the name is too wide), or grey with the word
// READY when nothing records.
func RecordingFace(f view.Face, rec state.State) view.Face {
	app, named := rec.Get("app")
	switch {
	case rec.Name != "on":
		f.Tone, f.Sub = "idle", "Ready"
	case !named || app == "":
		f.Tone, f.Sub = "active", "Live"
	default:
		f.Tone, f.Sub, f.SubFallback = "active", app, "Live"
	}
	return f
}

// RecordingState gives the state of the recording source.
func RecordingState(r Recording) state.State {
	switch {
	case !r.On:
		return state.New("off")
	case r.App == "":
		return state.New("on")
	}
	return state.New("on", "app", r.App)
}

// NeedsState gives the state of the needs source.
func NeedsState(in Inputs, ns []Need) state.State {
	if !in.Known {
		return state.State{}
	}
	for _, n := range ns {
		if n.Default == in.Default && !in.Has(n.Input) {
			return state.New("missing", "input", n.Input)
		}
	}
	return state.New("ok")
}

// needsOf reads the args of the needs source: pairs. A last odd arg is
// dropped.
func needsOf(args []string) []Need {
	out := make([]Need, 0, len(args)/2)
	for i := 0; i+1 < len(args); i += 2 {
		out = append(out, Need{Default: args[i], Input: args[i+1]})
	}
	return out
}

// server is the module's view of the sound server, on the loop. It
// starts each watch of the driver at the first open of its source, so
// only what the config uses runs.
type server struct {
	h   module.Host
	srv Server
	ctx context.Context

	rec        Recording
	recHas     bool
	recStarted bool
	recs       map[int]func(state.State)

	in        Inputs
	inHas     bool
	inStarted bool
	needs     map[int]*needsHandle

	next int
}

// recorded takes a state of the driver, on the loop. Only a change
// emits.
func (a *server) recorded(r Recording) {
	a.recHas = true
	if r == a.rec {
		return
	}
	a.rec = r
	st := RecordingState(r)
	for _, id := range sortedKeys(a.recs) {
		a.recs[id](st)
	}
}

// inputs takes the inputs of the driver, on the loop. Each change emits
// on every needs source, also when its own state stays the same.
func (a *server) inputs(in Inputs) {
	a.inHas = true
	if in.Equal(a.in) {
		return
	}
	a.in = in
	for _, id := range sortedKeys(a.needs) {
		n := a.needs[id]
		n.emit(NeedsState(in, n.ns))
	}
}

func sortedKeys[T any](m map[int]T) []int {
	out := make([]int, 0, len(m))
	for id := range m {
		out = append(out, id)
	}
	sort.Ints(out)
	return out
}

// recordingSource is the source "audio.recording". It has no state
// until the driver tells one.
type recordingSource struct{ a *server }

func (s recordingSource) Open(_ core.Env, emit func(state.State)) core.Handle {
	a := s.a
	id := a.next
	a.next++
	a.recs[id] = emit
	if !a.recStarted && a.srv != nil {
		a.recStarted = true
		h := a.h
		a.srv.Recording(a.ctx, func(r Recording) { h.Post(func() { a.recorded(r) }) })
	}
	refresh := func() {
		if a.recHas {
			emit(RecordingState(a.rec))
		}
	}
	refresh()
	return &handle{h: a.h, refresh: refresh, close: func() { delete(a.recs, id) }}
}

// needsSource is the source "audio.needs". It has no state until the
// driver tells the inputs.
type needsSource struct{ a *server }

type needsHandle struct {
	ns   []Need
	emit func(state.State)
}

func (s needsSource) Open(env core.Env, emit func(state.State)) core.Handle {
	a := s.a
	id := a.next
	a.next++
	n := &needsHandle{ns: needsOf(env.Args), emit: emit}
	a.needs[id] = n
	if !a.inStarted && a.srv != nil {
		a.inStarted = true
		h := a.h
		a.srv.Inputs(a.ctx, func(in Inputs) { h.Post(func() { a.inputs(in) }) })
	}
	refresh := func() {
		if a.inHas {
			emit(NeedsState(a.in, n.ns))
		}
	}
	refresh()
	return &handle{h: a.h, refresh: refresh, close: func() { delete(a.needs, id) }}
}

// handle is an open source of the module. A refresh emits what the
// module knows: the driver pushes each change.
type handle struct {
	h       module.Host
	refresh func()
	close   func()
}

func (h *handle) Refresh(done func()) {
	h.refresh()
	if done != nil {
		// The emit posts; done comes after it.
		h.h.Post(done)
	}
}

func (h *handle) Close() { h.close() }

// muteAction is "audio.mute-input" or "audio.unmute-input".
type muteAction struct {
	srv   Server
	muted bool
}

func (m muteAction) Do(ctx context.Context, _ core.Exec, _ []string) core.Result {
	r := core.Result{Name: UnmuteInput}
	if m.muted {
		r.Name = MuteInput
	}
	if err := m.srv.SetInputMute(ctx, m.muted); err != nil {
		r.Code, r.Stderr = 1, err.Error()
	}
	return r
}

// SampleFaces are the sample faces of a key that the section names,
// for `tally render`: recording-* (a program records, one with no name,
// a name that is too wide, nothing records) and needs-missing.
func (m *mod) SampleFaces(parsed any, k module.SampleKey) []module.FaceSample {
	slot, face := k.Slot, k.Face
	sec, _ := parsed.(Section)
	var out []module.FaceSample
	for _, s := range sec.Slots {
		if s.ID != slot {
			continue
		}
		live := face(state.New("live"))
		if s.Recording {
			for _, r := range []struct {
				name string
				rec  Recording
			}{
				{"firefox", Recording{On: true, App: "Firefox"}},
				{"no-name", Recording{On: true}},
				{"too-wide", Recording{On: true, App: "Microsoft Teams (Preview)"}},
				{"ready", Recording{}},
			} {
				out = append(out, module.FaceSample{Name: "recording-" + r.name, Face: RecordingFace(live, RecordingState(r.rec))})
			}
		}
		if len(s.Needs) > 0 {
			out = append(out, module.FaceSample{Name: "needs-missing", Face: m.noMic(live)})
		}
	}
	return out
}
