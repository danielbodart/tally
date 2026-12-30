package engine

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/jsfmt"
	"github.com/danielbodart/tally/look/theme"
	"github.com/danielbodart/tally/look/view"
)

// The configuration mode: a menu along the LCD strip. Dial 1 picks the
// section, dial 2 the setting, dial 3 changes the value and dial 4 picks
// the sample panel. The keys show the real faces with the edited look.
// No configured command runs while it shows.
//
// Turns never wrap: they stop at the first and the last item, and at the
// bounds of a value. The one exception is the hue on dial 4 in the
// Colours section: it wraps from 359° to 0°. A press of dial 1, 2 or 4
// goes to the next item and wraps. A press of dial 3 resets a number or
// a colour to its base value, and steps an enumeration to its next
// value, with wrap.
//
// In the Colours section, dial 3 picks the colour from the palette (Nix,
// the swatches, Custom) and dial 4 tunes it: a turn changes the hue, the
// saturation or the lightness and makes the colour Custom; a press
// steps from H to S to L, with wrap.

// IdleFor is how long the mode waits for input before it saves and ends.
const IdleFor = 2 * time.Minute

// The steps of one tick of dial 4 in the Colours section: the hue in
// degrees, the saturation and the lightness in percent.
const (
	hueStep, satStep, lightStep = 2, 1, 1
)

// swatches are the palette of the Colours section. Its entries are Nix
// (the base colour), the swatches, then Custom.
var swatches = theme.Swatches()

// customEntry is the index of Custom in the palette.
var customEntry = len(swatches) + 1

// The zoom of the Keys section, in percent.
const (
	zoomMin, zoomMax, zoomStep = 70, 140, 5
)

// zoomed are the key values that the zoom scales.
var zoomed = []string{"iconSize", "iconAloneSize", "labelSize", "minLabelSize", "subSize", "iconToLabel", "labelToSub"}

// kind is the kind of a setting. A new kind (a colour, for example) adds
// a case to turn, press and value.
type kind int

const (
	// kindNumber is a number from min to max in steps.
	kindNumber kind = iota
	// kindChoice is one of a few values, such as a weight or on and off.
	kindChoice
	// kindAction does something on a press, such as "Reset all".
	kindAction
	// kindColor is a main colour of the theme: dial 3 picks it from the
	// palette, dial 4 tunes it.
	kindColor
)

// setting is one line of a section.
type setting struct {
	label string
	kind  kind
	// For a number: the bounds, the step of one tick and the unit.
	min, max, step float64
	unit           string
	// For a choice: the values and their names.
	values []float64
	names  []string
	// get and set read and change the value in the mode; base gives the
	// value that a reset goes to. set gives the reason when the new value
	// is refused, or "".
	get, base func(m *mode) float64
	set       func(m *mode, v float64) string
	// saved tells that the value is part of the look, so a value other
	// than base is a change to save.
	saved bool
	// act is the press of an action.
	act func(m *mode)
	// colour is the main colour of a kindColor setting.
	colour theme.ColorField
}

type section struct {
	name     string
	settings []setting
}

// mode is the state of the configuration mode.
type mode struct {
	deck *deck
	// entry is the look when the mode began; edit is the edited look.
	entry, edit config.Look
	// zoom is in percent; zoomFrom holds the key values that it scales.
	zoom     float64
	zoomFrom theme.Layout
	sections []section
	sec      int
	index    []int
	preview  int
	// pattern shows the test pattern. compare shows the base look; so do
	// held keys.
	pattern, compare bool
	held             int

	// pick is the palette entry of each colour, by name: two entries can
	// have the same colour. custom is the last Custom colour of each.
	// channel is what dial 4 tunes: 0 H, 1 S, 2 L. tuning keeps the HSL
	// of the colour that dial 4 set last, so a turn does not drift.
	pick    map[string]int
	custom  map[string]string
	channel int
	tuning  tuning

	refusal      string
	refusalGen   int
	refusalTimer clock.Timer

	// armed tells that the chord was pushed in the mode: a release saves
	// and ends, a hold of DiscardAfter discards and ends.
	armed   bool
	discard discardTimer
	idle    discardTimer
}

// tuning is the HSL that dial 4 set last: the colour name and its hex.
type tuning struct {
	name, hex string
	h, s, l   float64
}

// previews are the sample panels of dial 4.
var previews = []view.PanelKind{view.PanelLevel, view.PanelBalance, view.PanelNowPlaying}

// enter starts the configuration mode.
func (d *deck) enter() {
	m := &mode{deck: d, entry: d.e.look, edit: d.e.look, zoom: 100, zoomFrom: d.e.look.Theme,
		pick: map[string]int{}, custom: map[string]string{}}
	m.sections = m.build()
	m.index = make([]int, len(m.sections))
	// A key hold ends without its action; its release does nothing.
	d.stopGestures(true)
	d.hideStrip()
	d.closeBig(false)
	d.stopSlide()
	d.nav.stop()
	d.mode = m
	d.e.log("configuration mode: on")
	m.touch()
	m.draw()
}

// leave ends the configuration mode. With save, the edited look shows
// from now on and is saved; else the look of the entry shows again.
func (d *deck) leave(save bool, why string) {
	m := d.mode
	if m == nil {
		return
	}
	m.stop()
	d.mode = nil
	if save {
		if m.edit != d.e.look {
			d.e.look = m.edit
			for _, p := range d.e.players {
				p.out.SetLayout(d.e.look.Theme)
			}
			// The mode saves the brightness too.
			d.bright.saving = false
			d.emitBrightness()
			if d.e.d.Save != nil {
				if err := d.e.d.Save(d.e.look); err != nil {
					d.e.log("configuration mode: cannot save: " + err.Error())
				}
			}
		}
		d.e.log("configuration mode: saved (" + why + ")")
	} else {
		d.e.log("configuration mode: discarded (" + why + ")")
	}
	d.surface.SetLayout(d.e.look.Theme)
	d.surface.SetBrightness(int(d.e.look.Brightness))
	d.leftMode(save && m.edit.Brightness != m.entry.Brightness)
	d.drawAll()
	d.showWork()
}

func (m *mode) stop() {
	m.discard.stop()
	m.idle.stop()
	m.refusalGen++
	if m.refusalTimer != nil {
		m.refusalTimer.Stop()
		m.refusalTimer = nil
	}
}

// touch starts the idle time again.
func (m *mode) touch() {
	m.idle.stop()
	g := m.idle.gen
	m.idle.timer = m.deck.e.after(IdleFor, func() {
		if m.deck.mode == m && m.idle.gen == g {
			m.deck.leave(true, "no input for "+IdleFor.String())
		}
	})
}

// chordHeld starts the hold that discards.
func (m *mode) chordHeld() {
	m.armed = true
	m.discard.stop()
	g := m.discard.gen
	m.discard.timer = m.deck.e.after(DiscardAfter, func() {
		if m.deck.mode == m && m.discard.gen == g && m.armed {
			m.deck.leave(false, "chord held")
		}
	})
}

// key takes a key push or release: a held key shows the base look.
func (m *mode) key(down bool) {
	if down {
		m.held++
	} else if m.held > 0 {
		m.held--
	}
	m.draw()
}

// nix tells that the deck shows the base look.
func (m *mode) nix() bool { return m.compare || m.held > 0 }

// shown gives the look that the deck shows, and if the test pattern shows.
func (m *mode) shown() (config.Look, bool) {
	if m.nix() {
		return m.deck.base, false
	}
	return m.edit, m.pattern
}

func (m *mode) current() *setting {
	s := &m.sections[m.sec]
	return &s.settings[m.index[m.sec]]
}

func clampInt(v, lo, hi int) int { return max(lo, min(hi, v)) }

func (m *mode) turn(dial, ticks int) {
	switch dial {
	case 0:
		m.selectSection(clampInt(m.sec+ticks, 0, len(m.sections)-1))
	case 1:
		m.index[m.sec] = clampInt(m.index[m.sec]+ticks, 0, len(m.sections[m.sec].settings)-1)
		m.clearRefusal()
	case 2:
		m.change(func(s *setting) { m.turnValue(s, ticks) })
	case 3:
		if m.inColours() {
			m.change(func(s *setting) { m.tune(s, ticks) })
			break
		}
		m.preview = clampInt(m.preview+ticks, 0, len(previews)-1)
	}
	m.draw()
}

func (m *mode) press(dial int) {
	switch dial {
	case 0:
		m.selectSection((m.sec + 1) % len(m.sections))
	case 1:
		m.index[m.sec] = (m.index[m.sec] + 1) % len(m.sections[m.sec].settings)
		m.clearRefusal()
	case 2:
		m.change(m.pressValue)
	case 3:
		if m.inColours() {
			m.channel = (m.channel + 1) % 3
			m.clearRefusal()
			break
		}
		m.preview = (m.preview + 1) % len(previews)
	}
	m.draw()
}

// inColours tells that the Colours section shows: dial 4 tunes.
func (m *mode) inColours() bool { return m.sections[m.sec].name == "Colours" }

// selectSection goes to a section, and shows the sample panel that its
// values change.
func (m *mode) selectSection(i int) {
	if i != m.sec {
		m.clearRefusal()
	}
	m.sec = i
	switch m.sections[i].name {
	case "Panels":
		if previews[m.preview] == view.PanelNowPlaying {
			m.preview = 0
		}
	case "Now playing":
		m.preview = len(previews) - 1
	}
}

// change runs a change of dial 3. While the deck shows the base look by
// the Compare setting, a change of any other setting first goes back to
// the edited look, and does nothing else.
func (m *mode) change(f func(*setting)) {
	s := m.current()
	if m.compare && s.label != "Compare" {
		m.compare = false
		return
	}
	f(s)
}

func (m *mode) turnValue(s *setting, ticks int) {
	switch s.kind {
	case kindNumber:
		dir := 1.0
		if ticks < 0 {
			dir, ticks = -1, -ticks
		}
		for range ticks {
			v := s.get(m)
			next := jsfmt.RoundTo(v+dir*s.step, 1e6)
			if next > s.max || next < s.min {
				bound := math.Max(s.min, math.Min(s.max, next))
				if bound == v {
					if dir > 0 {
						m.refuse("max " + format(s.max, s.unit))
					} else {
						m.refuse("min " + format(s.min, s.unit))
					}
					return
				}
				next = bound
			}
			if why := s.set(m, next); why != "" {
				m.refuse(why)
				return
			}
		}
		m.clearRefusal()
	case kindChoice:
		i := clampInt(m.choiceIndex(s)+ticks, 0, len(s.values)-1)
		if why := s.set(m, s.values[i]); why != "" {
			m.refuse(why)
			return
		}
		m.clearRefusal()
	case kindColor:
		cur := m.entryIndex(s)
		m.pickEntry(s, clampInt(cur+ticks, 0, customEntry))
	}
}

// pickEntry sets a colour to an entry of the palette.
func (m *mode) pickEntry(s *setting, i int) {
	if why := m.setColour(s, m.entryColour(s, i)); why != "" {
		m.refuse(why)
		return
	}
	m.pick[s.colour.Name] = i
	m.clearRefusal()
}

func (m *mode) colourOf(s *setting) string   { return s.colour.Of(m.edit.Theme.Colors) }
func (m *mode) colourBase(s *setting) string { return s.colour.Of(m.deck.base.Theme.Colors) }

func (m *mode) setColour(s *setting, hex string) string {
	l := m.edit
	s.colour.Set(&l.Theme.Colors, hex)
	return m.try(l)
}

// entryColour gives the colour of a palette entry. Custom is the last
// colour that dial 4 made; before that, it is the colour that showed
// when the mode began, so a tune starts from the colour that you know.
func (m *mode) entryColour(s *setting, i int) string {
	switch {
	case i == 0:
		return m.colourBase(s)
	case i <= len(swatches):
		return swatches[i-1].Hex
	}
	if c := m.custom[s.colour.Name]; c != "" {
		return c
	}
	return s.colour.Of(m.entry.Theme.Colors)
}

// entryIndex gives the palette entry of a colour: the one picked last if
// it still has the colour, else Nix, a swatch or Custom. A colour that
// is none of these is the Custom colour.
func (m *mode) entryIndex(s *setting) int {
	cur := m.colourOf(s)
	if i, ok := m.pick[s.colour.Name]; ok && m.entryColour(s, i) == cur {
		return i
	}
	if cur == m.colourBase(s) {
		return 0
	}
	for i, w := range swatches {
		if w.Hex == cur {
			return i + 1
		}
	}
	m.custom[s.colour.Name] = cur
	return customEntry
}

// hsl gives the HSL of a colour: the one that dial 4 set last, else the
// colour's, rounded to whole degrees and percents.
func (m *mode) hsl(s *setting, hex string) (h, sat, l float64) {
	if t := m.tuning; t.name == s.colour.Name && t.hex == hex {
		return t.h, t.s, t.l
	}
	h, sat, l = theme.HSLOf(hex)
	return math.Mod(math.Round(h), 360), math.Round(sat), math.Round(l)
}

// tune is a turn of dial 4: it changes one channel of the colour, and
// makes it Custom. The hue wraps; the saturation and the lightness stop
// at 0 % and 100 %.
func (m *mode) tune(s *setting, ticks int) {
	h, sat, l := m.hsl(s, m.colourOf(s))
	step := func(v, by float64) (float64, bool) {
		next := v + by*float64(ticks)
		if next > 100 || next < 0 {
			bound := math.Max(0, math.Min(100, next))
			if bound == v {
				if next > 100 {
					m.refuse("max 100%")
				} else {
					m.refuse("min 0%")
				}
				return v, false
			}
			next = bound
		}
		return next, true
	}
	ok := true
	switch m.channel {
	case 0:
		h = math.Mod(h+hueStep*float64(ticks), 360)
		if h < 0 {
			h += 360
		}
	case 1:
		sat, ok = step(sat, satStep)
	default:
		l, ok = step(l, lightStep)
	}
	if !ok {
		return
	}
	hex := theme.HexOfHSL(h, sat, l)
	if why := m.setColour(s, hex); why != "" {
		m.refuse(why)
		return
	}
	name := s.colour.Name
	m.tuning = tuning{name: name, hex: hex, h: h, s: sat, l: l}
	m.custom[name] = hex
	m.pick[name] = customEntry
	m.clearRefusal()
}

func (m *mode) pressValue(s *setting) {
	var why string
	switch s.kind {
	case kindNumber:
		why = s.set(m, s.base(m))
	case kindChoice:
		why = s.set(m, s.values[(m.choiceIndex(s)+1)%len(s.values)])
	case kindAction:
		s.act(m)
	case kindColor:
		m.pickEntry(s, 0)
		return
	}
	if why != "" {
		m.refuse(why)
		return
	}
	m.clearRefusal()
}

func (m *mode) choiceIndex(s *setting) int {
	v := s.get(m)
	for i, c := range s.values {
		if c == v {
			return i
		}
	}
	return 0
}

// refuse shows why a change was refused, for WarnFor.
func (m *mode) refuse(why string) {
	m.refusal = why
	if m.refusalTimer != nil {
		m.refusalTimer.Stop()
	}
	m.refusalGen++
	g := m.refusalGen
	m.refusalTimer = m.deck.e.after(WarnFor*time.Millisecond, func() {
		if m.deck.mode == m && m.refusalGen == g {
			m.refusal, m.refusalTimer = "", nil
			m.draw()
		}
	})
}

func (m *mode) clearRefusal() {
	if m.refusal == "" {
		return
	}
	m.refusal = ""
	m.refusalGen++
	if m.refusalTimer != nil {
		m.refusalTimer.Stop()
		m.refusalTimer = nil
	}
}

// try takes a new edited look if it passes the checks of the config. It
// gives the reason when it does not.
func (m *mode) try(l config.Look) string {
	if err := config.CheckLayout(l.Theme); err != nil {
		if e, ok := err.(*config.Error); ok && e.Short != "" {
			return e.Short
		}
		return "does not fit"
	}
	m.edit = l
	return ""
}

// build makes the sections and their settings.
func (m *mode) build() []section {
	var keys, panels, now, blink, gestures []setting
	for _, f := range config.ThemeFields() {
		s := themeSetting(f)
		switch f.Section {
		case "key":
			keys = append(keys, s)
		case "panel":
			panels = append(panels, s)
		case "nowPlaying":
			now = append(now, s)
		case "blink":
			blink = append(blink, s)
		case "gestures":
			gestures = append(gestures, s)
		}
	}
	zoom := setting{label: "Zoom", kind: kindNumber, min: zoomMin, max: zoomMax, step: zoomStep, unit: "%",
		get:  func(m *mode) float64 { return m.zoom },
		base: func(*mode) float64 { return 100 },
		set:  (*mode).setZoom,
	}
	area := func(label string, min float64, get func(*view.KeyArea) *int) setting {
		return setting{label: label, kind: kindNumber, min: min, max: config.MaxInset, step: 1, unit: "px", saved: true,
			get:  func(m *mode) float64 { return float64(*get(&m.edit.KeyArea)) },
			base: func(m *mode) float64 { return float64(*get(&m.deck.base.KeyArea)) },
			set: func(m *mode, v float64) string {
				l := m.edit
				*get(&l.KeyArea) = int(v)
				a := &l.KeyArea
				if label == "Inset" {
					// A smaller inset pulls the offset in with it.
					a.X, a.Y = clampInt(a.X, -a.Inset, a.Inset), clampInt(a.Y, -a.Inset, a.Inset)
				} else if abs(int(v)) > a.Inset {
					return "offset is at most the inset"
				}
				return m.try(l)
			},
		}
	}
	onOff := func(label string, get func(m *mode) *bool, names ...string) setting {
		return setting{label: label, kind: kindChoice, values: []float64{0, 1}, names: names,
			get: func(m *mode) float64 {
				if *get(m) {
					return 1
				}
				return 0
			},
			base: func(*mode) float64 { return 0 },
			set:  func(m *mode, v float64) string { *get(m) = v == 1; return "" },
		}
	}
	return []section{
		{"Theme", themeSettings()},
		{"Keys", append([]setting{zoom}, keys...)},
		{"Panels", panels},
		{"Now playing", now},
		{"Blink", blink},
		{"Gestures", gestures},
		{"Key area", []setting{
			area("Inset", 0, func(a *view.KeyArea) *int { return &a.Inset }),
			area("Offset X", -config.MaxInset, func(a *view.KeyArea) *int { return &a.X }),
			area("Offset Y", -config.MaxInset, func(a *view.KeyArea) *int { return &a.Y }),
			onOff("Test pattern", func(m *mode) *bool { return &m.pattern }, "Off", "On"),
		}},
		{"Colours", colourSettings()},
		{"Deck", []setting{
			{label: "Brightness", kind: kindNumber, min: 0, max: 100, step: 5, unit: "%", saved: true,
				get:  func(m *mode) float64 { return m.edit.Brightness },
				base: func(m *mode) float64 { return m.deck.base.Brightness },
				set: func(m *mode, v float64) string {
					l := m.edit
					l.Brightness = v
					return m.try(l)
				},
			},
			onOff("Compare", func(m *mode) *bool { return &m.compare }, "Edited", "Nix"),
			{label: "Reset all", kind: kindAction, act: func(m *mode) {
				m.edit, m.zoom, m.zoomFrom, m.compare = m.deck.base, 100, m.deck.base.Theme, false
			}},
		}},
	}
}

// themeSettings are the settings of the Theme section: the preset, the
// live style and the on style. A choice holds the index of its value.
func themeSettings() []setting {
	presets := theme.PresetNames()
	var labels []string
	for _, n := range presets {
		p, _ := theme.PresetOf(n)
		labels = append(labels, p.Label)
	}
	presetIndex := func(l *theme.Layout) float64 {
		name := l.Colors.Base().Name
		for i, n := range presets {
			if n == name {
				return float64(i)
			}
		}
		return 0
	}
	styles := theme.LiveStyles()
	styleIndex := func(l *theme.Layout) float64 {
		for i, s := range styles {
			if s == l.LiveStyle() {
				return float64(i)
			}
		}
		return 0
	}
	onStyles := theme.OnStyles()
	onIndex := func(l *theme.Layout) float64 {
		for i, s := range onStyles {
			if s == l.OnStyle() {
				return float64(i)
			}
		}
		return 0
	}
	choice := func(label string, names []string, get func(*theme.Layout) float64, set func(*theme.Layout, int)) setting {
		s := setting{label: label, kind: kindChoice, names: names, saved: true,
			get:  func(m *mode) float64 { return get(&m.edit.Theme) },
			base: func(m *mode) float64 { return get(&m.deck.base.Theme) },
			set: func(m *mode, v float64) string {
				l := m.edit
				set(&l.Theme, int(v))
				return m.try(l)
			},
		}
		for i := range names {
			s.values = append(s.values, float64(i))
		}
		return s
	}
	title := func(all []string) []string {
		out := make([]string, len(all))
		for i, s := range all {
			out[i] = strings.ToUpper(s[:1]) + s[1:]
		}
		return out
	}
	return []setting{
		choice("Preset", labels, presetIndex, func(l *theme.Layout, i int) {
			l.Colors.Preset = presets[i]
			if i == 0 {
				l.Colors.Preset = ""
			}
		}),
		choice("Live style", title(styles), styleIndex, func(l *theme.Layout, i int) { l.SetLiveStyle(styles[i]) }),
		choice("On style", title(onStyles), onIndex, func(l *theme.Layout, i int) { l.SetOnStyle(onStyles[i]) }),
	}
}

// colourSettings are the settings of the Colours section: each main
// colour of the theme, in the order of theme.ColorFields().
func colourSettings() []setting {
	var out []setting
	for _, f := range theme.ColorFields() {
		out = append(out, setting{label: f.Label, kind: kindColor, saved: true, colour: f})
	}
	return out
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// themeSetting is the setting of a theme value. A weight is a choice.
func themeSetting(f config.ThemeField) setting {
	s := setting{label: f.Label, kind: kindNumber, min: f.Min, max: f.Max, step: f.Step, unit: f.Unit, saved: true,
		get:  func(m *mode) float64 { return f.Get(&m.edit.Theme) },
		base: func(m *mode) float64 { return f.Get(&m.deck.base.Theme) },
		set: func(m *mode, v float64) string {
			l := m.edit
			f.Set(&l.Theme, v)
			why := m.try(l)
			if why == "" && f.Section == "key" && isZoomed(f.Name) {
				// A value set by hand is the new start of the zoom.
				m.zoom, m.zoomFrom = 100, m.edit.Theme
			}
			return why
		},
	}
	if f.Weight {
		s.kind = kindChoice
		for _, w := range theme.Weights() {
			s.values = append(s.values, float64(w))
			s.names = append(s.names, strconv.Itoa(w))
		}
	}
	return s
}

func isZoomed(name string) bool {
	for _, z := range zoomed {
		if z == name {
			return true
		}
	}
	return false
}

// setZoom scales the zoomed key values from zoomFrom, to 0.5 px, in
// their bounds.
func (m *mode) setZoom(z float64) string {
	l := m.edit
	for _, f := range config.ThemeFields() {
		if f.Section != "key" || !isZoomed(f.Name) {
			continue
		}
		v := math.Round(f.Get(&m.zoomFrom)*z/100*2) / 2
		f.Set(&l.Theme, math.Max(f.Min, math.Min(f.Max, v)))
	}
	if why := m.try(l); why != "" {
		return why
	}
	m.zoom = z
	return ""
}

// changed tells if a setting holds a change from the base.
func (m *mode) changed(s *setting) bool {
	switch {
	case s.label == "Zoom":
		return m.zoom != 100
	case s.kind == kindColor:
		return m.colourOf(s) != m.colourBase(s)
	case s.saved:
		return s.get(m) != s.base(m)
	}
	return false
}

func (m *mode) sectionChanged(sec *section) bool {
	for i := range sec.settings {
		if m.changed(&sec.settings[i]) {
			return true
		}
	}
	return false
}

// changes counts the values that differ from the base.
func (m *mode) changes() int {
	n := 0
	for i := range m.sections {
		for j := range m.sections[i].settings {
			if s := &m.sections[i].settings[j]; s.saved && m.changed(s) {
				n++
			}
		}
	}
	return n
}

// format writes a value with its unit, to 0.0001.
func format(v float64, unit string) string {
	return jsfmt.String(jsfmt.RoundTo(v, 1e4)) + unit
}

// draw shows the mode: the look on the keys and the four panels.
func (m *mode) draw() {
	d := m.deck
	l, pattern := m.shown()
	d.surface.SetLayout(l.Theme)
	d.surface.SetBrightness(int(l.Brightness))
	for i := range d.keyViews {
		d.showKey(i)
	}
	nix := m.nix()

	names := make([]string, len(m.sections))
	for i := range m.sections {
		names[i] = m.sections[i].name
	}
	d.surface.DrawPanel(0, view.Panel{Kind: view.PanelWheel, Wheel: wheel("Settings", names, m.sec, func(i int) bool {
		return m.sectionChanged(&m.sections[i])
	}, nil, nix)})

	sec := &m.sections[m.sec]
	labels := make([]string, len(sec.settings))
	for i := range sec.settings {
		labels[i] = sec.settings[i].label
	}
	var chips func(int) string
	if m.inColours() {
		chips = func(i int) string { return sec.settings[i].colour.Of(l.Theme.Colors) }
	}
	d.surface.DrawPanel(1, view.Panel{Kind: view.PanelWheel, Wheel: wheel(sec.name, labels, m.index[m.sec], func(i int) bool {
		return m.changed(&sec.settings[i])
	}, chips, nix)})

	s := m.current()
	if s.kind == kindColor {
		d.surface.DrawPanel(2, view.Panel{Kind: view.PanelWheel, Wheel: m.palette(s, nix)})
	} else {
		d.surface.DrawPanel(2, view.Panel{Kind: view.PanelValue, Value: m.value(s, nix)})
	}

	var p view.Panel
	switch {
	case s.kind == kindColor:
		h, sat, lt := m.hsl(s, s.colour.Of(l.Theme.Colors))
		p = view.Panel{Kind: view.PanelTune, Tune: view.Tune{Color: s.colour.Name, H: h, S: sat, L: lt, Channel: m.channel, Nix: nix}}
	case pattern:
		p = view.Panel{Kind: view.PanelTestPattern}
	default:
		p = m.sample(previews[m.preview])
	}
	p.Last = true
	d.surface.DrawPanel(3, p)
}

// wheel is a list panel. chips, if not nil, gives the colour chip of
// each item.
func wheel(caption string, items []string, i int, changed func(int) bool, chips func(int) string, nix bool) view.Wheel {
	chip := func(j int) string {
		if chips == nil {
			return ""
		}
		return chips(j)
	}
	w := view.Wheel{Caption: caption, Index: i, Count: len(items), Cur: items[i], CurDot: changed(i), CurChip: chip(i), Nix: nix}
	if i > 0 {
		w.Prev, w.PrevDot, w.PrevChip = items[i-1], changed(i-1), chip(i-1)
	}
	if i < len(items)-1 {
		w.Next, w.NextDot, w.NextChip = items[i+1], changed(i+1), chip(i+1)
	}
	return w
}

// palette is panel 3 of a colour: the palette as a list, with chips. Its
// dot marks a colour that is not the base colour.
func (m *mode) palette(s *setting, nix bool) view.Wheel {
	names := make([]string, 0, customEntry+1)
	names = append(names, "Nix")
	for _, w := range swatches {
		names = append(names, w.Name)
	}
	names = append(names, "Custom")
	cur := m.entryIndex(s)
	w := wheel("Palette", names, cur, func(i int) bool { return i == cur && m.changed(s) },
		func(i int) string { return m.entryColour(s, i) }, nix)
	w.Refusal = m.refusal
	return w
}

func (m *mode) value(s *setting, nix bool) view.Value {
	v := view.Value{Caption: s.label, Refusal: m.refusal, Nix: nix}
	switch s.kind {
	case kindNumber:
		x, b := s.get(m), s.base(m)
		v.Value = format(x, s.unit)
		if x != b {
			v.Was = "was " + format(b, s.unit)
		}
		v.HasBar = true
		v.Fraction = (x - s.min) / (s.max - s.min)
		v.Base = (b - s.min) / (s.max - s.min)
		v.Hint = "press: reset"
		v.Range = format(s.min, s.unit) + " – " + format(s.max, s.unit)
	case kindChoice:
		i := m.choiceIndex(s)
		v.Value = s.names[i]
		if b := s.base(m); s.saved && s.get(m) != b {
			for j, c := range s.values {
				if c == b {
					v.Was = "was " + s.names[j]
				}
			}
		}
		v.Amber = s.label == "Compare" && m.compare
		v.Hint = "press: next"
		v.Range = strings.Join(s.names, " / ")
	case kindAction:
		n := m.changes()
		if n == 1 {
			v.Value = "1 change"
		} else {
			v.Value = strconv.Itoa(n) + " changes"
		}
		v.Hint = "press: reset all to Nix"
	}
	return v
}

// sample is the sample panel of a kind: the view of the first dial of
// that kind when it has data, else sample data.
func (m *mode) sample(k view.PanelKind) view.Panel {
	for _, p := range m.deck.panelViews {
		if p.Kind != k {
			continue
		}
		if (k == view.PanelLevel && p.Level.HasValue) || (k == view.PanelBalance && p.Balance.HasPosition) ||
			(k == view.PanelNowPlaying && p.NowPlaying.HasTrack) {
			p.Warn = false
			return p
		}
	}
	switch k {
	case view.PanelLevel:
		return view.Panel{Kind: k, Level: view.Level{Label: "Volume", Value: 40, HasValue: true, Badge: true}}
	case view.PanelBalance:
		return view.Panel{Kind: k, Balance: view.Balance{Left: "Voices", Right: "Music", Position: -30, HasPosition: true}}
	}
	return view.Panel{Kind: k, NowPlaying: view.NowPlaying{HasTrack: true, Track: view.Track{
		Status: "paused", Source: "Spotify", Title: "Everything In Its Right Place", Artist: "Radiohead",
		Progress: 0.38, HasProgress: true,
	}}}
}
