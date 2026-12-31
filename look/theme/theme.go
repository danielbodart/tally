// Package theme holds the "Broadcast desk" design tokens and the built-in
// icons: plain data, copied from src/render/theme.ts and
// src/render/icons.ts. The icons of the AV deck are SVG files in icons/. The config checks tone and icon names against it,
// and the templates draw with it. The order of the names is part of the
// contract: the config's error messages list them in this order.
//
// The approved mockup draws a key at 182 px; the real key is 120 px.
// Original scales its sizes by 120/182 and raises the text where it was
// too small to read on the 14 mm key. Defaults are larger again: they
// were tuned on the deck with the configuration mode.
//
// The tokens of the design are the native preset. presets.go adds the
// other presets: other colours for the same tones, as fixed data.
package theme

import (
	"embed"
	"maps"

	"github.com/danielbodart/tally/look/svgicon"
)

// FontFamily is the family name in the SVG text elements.
const FontFamily = "Barlow Condensed"

// Tone is one key's colours: background, icon, label and state word.
type Tone struct {
	BG, Icon, Label, Sub string
}

// RunningTone is the tone of all that runs: a press, a device that warms
// up, a step of the work queue. Its one colour is the state word, the dot,
// the ring that goes round, and the mark of a step.
const RunningTone = "running"

// toneNames is the order of the tones in error messages.
var toneNames = []string{"idle", "active", "on", "live", "alert", "dim", RunningTone}

var tones = map[string]Tone{
	"idle":   {BG: "#26282C", Icon: "#E9EAEC", Label: "#F4F4F5", Sub: "#A5A8AE"},
	"active": {BG: "#2BD46A", Icon: "#07130B", Label: "#07130B", Sub: "#07130B"},
	"on":     {BG: "#FFB000", Icon: "#1A1200", Label: "#1A1200", Sub: "#1A1200"},
	"live":   {BG: "#26282C", Icon: "#E9EAEC", Label: "#F4F4F5", Sub: "#4BE08A"},
	"alert":  {BG: "#D61F26", Icon: "#FFFFFF", Label: "#FFFFFF", Sub: "#FFFFFF"},
	// Not in the mockup. "Closed" and "offline": the idle key, faded.
	"dim": {BG: "#1B1C1F", Icon: "#5C5F66", Label: "#7A7D84", Sub: "#5C5F66"},
	// Not in the mockup. The idle key, with an amber word.
	RunningTone: {BG: "#26282C", Icon: "#E9EAEC", Label: "#F4F4F5", Sub: Amber},
}

// faceTones are tones that only tally sets, for the headset key. A
// config cannot name them, so they are not in toneNames.
var faceTones = map[string]Tone{
	// The headset plays its Bluetooth link, and its setup is the active one.
	"bluetooth": {BG: "#4DA3FF", Icon: "#04121F", Label: "#04121F", Sub: "#04121F"},
	// The headset plays its Bluetooth link, and another setup is active.
	"bluetooth-idle": {BG: "#183A63", Icon: "#D6E8FF", Label: "#F4F4F5", Sub: "#8EC5FF"},
}

// FaceToneOf gives the colours of a tone of the design, also of a tone
// that only tally sets. ok is false for an unknown name.
func FaceToneOf(name string) (t Tone, ok bool) {
	if t, ok = tones[name]; ok {
		return t, true
	}
	t, ok = faceTones[name]
	return t, ok
}

// battery holds the colours of a low battery. The mark and the percent
// show in this colour on a dark plate, so they read on any tone.
var battery = BatteryTokens{Low: "#FFB000", Critical: "#FF5A5F", Plate: "#07130B"}

// The paths of the badges, on the 24-unit grid of the icons. A badge is
// a small mark in the top-right corner of a face.
const (
	// BluetoothRune is the Bluetooth mark, as a stroke.
	BluetoothRune = "M7 7l10 10-5 5V2l5 5L7 17"
	// Bolt is the charging mark, filled.
	Bolt = "M13 2L4 14h7l-1 8 9-12h-7l1-8z"
	// HeadsetMark is the headset icon, for a badge.
	HeadsetMark = headset
	// PowerMark is the power symbol, as a stroke.
	PowerMark = "M12 3v8 M17.66 6.34a8 8 0 1 1-11.31 0"
)

// ToneNames gives the tone names in their fixed order.
func ToneNames() []string { return append([]string(nil), toneNames...) }

// ToneOf gives the colours of a tone. ok is false for an unknown name.
func ToneOf(name string) (t Tone, ok bool) {
	t, ok = tones[name]
	return t, ok
}

// onImage is the colours of a key on a background image, such as a cover.
var onImage = Tone{BG: "#000000", Icon: "#F4F4F5", Label: "#F4F4F5", Sub: "#D5D7DB"}

// Amber is the colour of what runs and of what failed. The ring that goes
// round tells the one from the other.
const Amber = "#F0962E"

// Ground is the dark colour of a field that is not a key: a part of a block
// on the strip, or a trackpad.
const Ground = "#17181B"

// The fixed values of a key face, in the 120 px design space. The sizes
// that a config can change are in Layout.
const (
	// KeySize is the size of a key face.
	KeySize = 120
	// KeyOutside is the colour outside the rounded corners. The bezel
	// covers most of it.
	KeyOutside = "#000000"
	// CapHeightRatio is the height of the caps in em: Barlow's caps are
	// 0.7 em.
	CapHeightRatio = 0.7
)

// lcd holds the fixed values of the LCD strip above the dials: its size
// and colours.
var lcd = LCDTokens{
	Width: 800, Height: 100, Segment: 200,
	BG: "#050506", Separator: "#1E1F22", Text: "#F4F4F5", Muted: "#A5A8AE", Track: "#26282C",
	Level: "#2BD46A", Alert: "#D61F26", Left: "#4DA3FF", Right: "#FFB000",
}

// LCD gives the fixed values of the LCD strip above the dials: its size
// and colours. The sizes that a config can change are in Layout.
// The colours are those of the design: a renderer draws with
// Colors.LCD(), which applies the theme's main colours.
func LCD() LCDTokens { return lcd }

// now holds the colours of the now-playing panel.
var now = NowTokens{Dim: "#5C5F66", Fill: "#4DA3FF"}

// Now gives the colours of the now-playing panel in the design.
func Now() NowTokens { return now }

// Weights gives the font weights in the binary: Barlow Condensed 500,
// 600 and 700.
func Weights() []int { return []int{500, 600, 700} }

// Layout holds the sizes, spaces and weights of the faces and panels.
// The optional "theme" object of the config changes them. Defaults gives
// the design. The values are in px of the design space: a key is 120 px
// and a panel is 200 x 100 px. Letter spacings are in em.
type Layout struct {
	Key   KeyLayout
	Panel PanelLayout
	// Blink is the rate of the keys whose state blinks.
	Blink BlinkLayout
	// Gestures are the times of the long press and the double tap.
	Gestures GestureLayout
	// List is the time of the cursor of a list dial.
	List ListLayout
	// Strip is what the strip shows over the panels: the error of a
	// failed press, and the progress of a composite action.
	Strip StripLayout
	// Colors are the preset and the main colours on top of it. The zero
	// Colors is the design.
	Colors Colors
}

// LiveStyle gives the live style of the lit tones: the key's own, else
// the preset's.
func (l Layout) LiveStyle() string {
	if l.Key.LiveStyle != "" {
		return l.Key.LiveStyle
	}
	return l.Colors.Base().Live
}

// SetLiveStyle changes the live style. It stores the preset's style as
// "", so the style follows the preset. It does not check the value.
func (l *Layout) SetLiveStyle(style string) {
	if style == l.Colors.Base().Live {
		style = ""
	}
	l.Key.LiveStyle = style
}

// OnStyle gives the on style: the key's own, else the preset's.
func (l Layout) OnStyle() string {
	if l.Key.OnStyle != "" {
		return l.Key.OnStyle
	}
	return l.Colors.Base().On
}

// SetOnStyle changes the on style. It stores the preset's style as "",
// so the style follows the preset. It does not check the value.
func (l *Layout) SetOnStyle(style string) {
	if style == l.Colors.Base().On {
		style = ""
	}
	l.Key.OnStyle = style
}

// BlinkLayout is the rate of a blink, in milliseconds. A blinking key
// shows its state for On, then the idle tone for Off. All blinking keys
// share one clock, so they blink together.
type BlinkLayout struct {
	On, Off float64
}

// ListLayout is the time of the cursor of a list dial, in
// milliseconds.
type ListLayout struct {
	// Idle is how long the cursor stays on an item with no turn, before
	// it goes back to the item now.
	Idle float64
}

// StripLayout is what the strip shows over the four panels.
type StripLayout struct {
	// Errors shows the steps of a failed press on the strip.
	Errors bool
	// Progress shows the steps of a composite action on the strip while
	// it runs.
	Progress bool
	// HoldFor is the one hold time of the strip, in milliseconds: a big
	// view closes this time after the last turn (unless the dial gives
	// its own), and the work queue goes this time after a good end.
	HoldFor float64
	// FailFor is the longest time that the failed face of a key (the state
	// "failed") stays after a press with no work queue, in milliseconds. Any
	// input clears it first.
	FailFor float64
}

// GestureLayout is the times of the key gestures, in milliseconds.
type GestureLayout struct {
	// LongPress is how long a key is held before its long press acts.
	LongPress float64
	// DoubleTap is how long tally waits after a tap for a second tap.
	DoubleTap float64
	// HoldFrom is when the ring of a hold starts to show. Before it, a
	// press shows nothing, so a tap does not flicker.
	HoldFrom float64
}

// KeyLayout holds the sizes of a key face.
type KeyLayout struct {
	// Icon is the size of the icon. Two lines of label make it smaller,
	// to MinIcon at the least (or Icon, if that is smaller).
	Icon, MinIcon float64
	// IconAlone is the size of the icon of a face with no label: it uses
	// the room of the label. With no state word too, the icon also takes
	// the room of the state word (IconToLabel and its cap height). An
	// IconAlone of Icon or less does not change the icon.
	IconAlone float64
	// Label is the largest label size. MinLabel is the smallest size
	// that FitLabelIn tries, in steps of 0.5.
	Label, MinLabel float64
	// Sub is the size of the state word. It is never larger than the label.
	Sub float64
	// StrokeWidth is in icon units: icons are 24-unit stroke icons.
	StrokeWidth float64
	// PadX is the space from the left and right edges to the label: the
	// label is at most 120 − 2 × PadX wide. PadY is the space from the
	// top and bottom edges: the stack of icon, label and state word is at
	// most 120 − 2 × PadY high. The stack is centred in the face.
	PadX, PadY float64
	// IconToLabel and LabelToSub are the spaces between the parts, from
	// cap top to cap bottom.
	IconToLabel, LabelToSub float64
	// LinePitch is the distance between two label lines, in em.
	LinePitch float64
	// LetterSpacing is the letter spacing of the label and the state
	// word, in em.
	LetterSpacing float64
	// Radius is the corner radius of the face.
	Radius float64
	// Border is the width of the ring, of the failure border and of the
	// outline of a lit key, along the edge of the face.
	Border float64
	// LiveStyle is how the lit tones show: LiveFill or LiveOutline. ""
	// is the live style of the preset. Use Layout.LiveStyle to read it
	// and Layout.SetLiveStyle to change it.
	LiveStyle string
	// OnStyle is how the "on" tone shows in the outline live style:
	// OnTone or OnCorners. "" is the on style of the preset. Use
	// Layout.OnStyle to read it and Layout.SetOnStyle to change it.
	OnStyle string
	// LiveDot draws a small dot in the strip's level colour before the
	// state word of a key in the "active" tone, in the outline live
	// style. The dot and the word are centred as one group. It is the
	// mark of the live input on the strip.
	LiveDot bool
	// The weights of the label and of the state word. On a cover, each
	// is one step heavier, up to 700.
	LabelWeight, SubWeight int
}

// PanelLayout holds the sizes of the level and balance panels, and the
// captions of all panels.
type PanelLayout struct {
	// The space from each panel edge to the content, as in CSS. The top
	// is from the edge to the cap top of the first line of text; the
	// bottom is from the bar to the edge.
	PadTop, PadRight, PadBottom, PadLeft float64
	// Caption is the size of the captions: the labels, the sources and
	// the badges. CaptionSpacing is their letter spacing, also of the
	// now-playing tag.
	Caption        float64
	CaptionWeight  int
	CaptionSpacing float64
	// Big is the size of the level figure. Value is the size of the
	// balance figures. FigureWeight is the weight of both.
	Big, Value   float64
	FigureWeight int
	// CaptionToValue is the space from the balance captions to the
	// figures, from baseline to cap top.
	CaptionToValue float64
	// BadgeGap is the space between the level bar and its badge.
	BadgeGap float64
	// Bar is the height of the level and balance bars. Marker is the
	// diameter of the balance marker.
	Bar, Marker float64
	// TickWidth is the width of the centre line of the balance bar.
	// TickOverhang is how far it goes above and below the bar.
	TickWidth, TickOverhang float64
	// Now is the now-playing panel.
	Now NowLayout
}

// NowLayout holds the sizes of the now-playing panel. Its source uses
// the caption size of PanelLayout.
type NowLayout struct {
	// The space from each panel edge to the content, as in CSS.
	PadTop, PadRight, PadBottom, PadLeft float64
	// Title, Artist and Tag are the text sizes. Tag is the PAUSED tag.
	Title, Artist, Tag                   float64
	TitleWeight, ArtistWeight, TagWeight int
	// CaptionToTitle is the space from the source baseline to the title
	// cap top. TitleToArtist is from the title baseline to the artist
	// cap top.
	CaptionToTitle, TitleToArtist float64
	// TagPadX and TagPadY are the space inside the tag around its word.
	// TagRadius is its corner radius. TagGap is the least space from the
	// source to the tag.
	TagPadX, TagPadY, TagRadius, TagGap float64
	// Bar is the height of the progress bar.
	Bar float64
}

// Defaults gives the layout of the design. Dan tuned these sizes on the
// deck with the configuration mode. They are larger than Original: the
// text is easier to read on the 14 mm keys and the LCD strip.
func Defaults() Layout {
	return Layout{
		Key: KeyLayout{
			Icon: 54, MinIcon: 24, IconAlone: 72, Label: 26, MinLabel: 12, Sub: 17, StrokeWidth: 2,
			PadX: 8, PadY: 8, IconToLabel: 8, LabelToSub: 8, LinePitch: 1.05, LetterSpacing: 0.04, Radius: 12, Border: 5,
			LabelWeight: 600, SubWeight: 500,
		},
		Panel: PanelLayout{
			PadTop: 14, PadRight: 14, PadBottom: 14, PadLeft: 14,
			Caption: 15, CaptionWeight: 600, CaptionSpacing: 0.08,
			Big: 30, Value: 22, FigureWeight: 700, CaptionToValue: 6, BadgeGap: 10,
			Bar: 8, Marker: 16, TickWidth: 2, TickOverhang: 4,
			Now: NowLayout{
				PadTop: 14, PadRight: 14, PadBottom: 14, PadLeft: 14,
				Title: 19, Artist: 16, Tag: 11, TitleWeight: 700, ArtistWeight: 500, TagWeight: 700,
				CaptionToTitle: 10, TitleToArtist: 7,
				TagPadX: 5, TagPadY: 4, TagRadius: 3, TagGap: 8, Bar: 8,
			},
		},
		Blink:    BlinkLayout{On: 500, Off: 500},
		Gestures: GestureLayout{LongPress: 500, DoubleTap: 250, HoldFrom: 200},
		List:     ListLayout{Idle: 5000},
		Strip:    StripLayout{Errors: true, HoldFor: 2000, FailFor: 120000},
	}
}

// Original gives the layout of the TypeScript tally: the first sizes of
// the design. The golden files in testdata/golden were recorded with it,
// so the render tests draw with it. The README gives the same layout as
// a config theme.
func Original() Layout {
	return Layout{
		// The red word of the tone that is now RunningTone, and the amber of a failure.
		Colors: Colors{Running: "#FF5A5F", Warn: "#FFB000"},
		Key: KeyLayout{
			Icon: 40, MinIcon: 24, IconAlone: 40, Label: 17, MinLabel: 12, Sub: 13, StrokeWidth: 2.25,
			PadX: 8, PadY: 8, IconToLabel: 11, LabelToSub: 8, LinePitch: 1.05, LetterSpacing: 0.04, Radius: 7, Border: 3,
			LabelWeight: 600, SubWeight: 500,
		},
		Panel: PanelLayout{
			PadTop: 18, PadRight: 18, PadBottom: 14, PadLeft: 18,
			Caption: 13, CaptionWeight: 600, CaptionSpacing: 0.08,
			Big: 30, Value: 22, FigureWeight: 700, CaptionToValue: 6, BadgeGap: 10,
			Bar: 6, Marker: 16, TickWidth: 2, TickOverhang: 4,
			Now: NowLayout{
				PadTop: 16, PadRight: 16, PadBottom: 14, PadLeft: 16,
				Title: 19, Artist: 15, Tag: 11, TitleWeight: 700, ArtistWeight: 500, TagWeight: 700,
				CaptionToTitle: 10, TitleToArtist: 7,
				TagPadX: 5, TagPadY: 4, TagRadius: 3, TagGap: 8, Bar: 3,
			},
		},
		Blink:    BlinkLayout{On: 500, Off: 500},
		Gestures: GestureLayout{LongPress: 500, DoubleTap: 250, HoldFrom: 200},
		List:     ListLayout{Idle: 5000},
		Strip:    StripLayout{Errors: true, HoldFor: 2000, FailFor: 120000},
	}
}

// Icon is a path on a 24-unit grid. Stroke icons get round caps and
// joins. A filled icon is filled and stroked. Solid is a second path that
// is always filled in the icon's colour. D or Solid can be "". Solid can
// hold more than one path, one on each line: each path fills by itself,
// as the shapes of an SVG file do.
type Icon struct {
	D      string
	Filled bool
	Solid  string
	// ViewBox is the grid of D and Solid: min x, min y, width and
	// height, as in SVG. The zero ViewBox is the 24-unit grid. The grid
	// fits the icon box and stays in its centre. The stroke width stays
	// in units of the 24-unit grid.
	ViewBox [4]float64
	// Image, when it is not "", is a data URI of a PNG. The icon box
	// shows it as it is, in its own colours. D and Solid are not read.
	Image string
}

// iconNames is the order of the icons in error messages.
var iconNames = []string{
	"speaker", "speaker-off", "headset", "headset-off", "camera", "camera-off",
	"pause", "play", "previous", "next", "fade-to-black", "mic", "mic-off",
	// The AV deck: files in icons/.
	"sky", "google", "disc", "nintendo-switch", "playstation", "monitor", "power", "bulb",
	"back", "up", "down", "left", "right", "ok", "home",
	// The PC key of the AV deck, and the buttons of the strip.
	"pc", "rewind", "fast-forward", "stop", "play-pause", "menu", "info",
	// The Steam logo for the PC key of the AV deck.
	"steam",
	// The Blu-ray Disc logo for the Blu-ray key of the AV deck.
	"bluray",
	// The DVD logo, also for the Blu-ray key of the AV deck.
	"dvd",
}

const (
	speaker = "M11 5L6 9H2v6h4l5 4V5z M15.5 8.5a5 5 0 0 1 0 7 M19 5a10 10 0 0 1 0 14"
	headset = "M3 14v-2a9 9 0 0 1 18 0v2 M21 14v4a2 2 0 0 1-2 2h-1v-6h3z M3 14v4a2 2 0 0 0 2 2h1v-6H3z"
	camera  = "M4 6h10a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2z M16 10l6-4v12l-6-4z"
	mic     = "M12 2a3 3 0 0 1 3 3v6a3 3 0 0 1-6 0V5a3 3 0 0 1 3-3z M19 10v1a7 7 0 0 1-14 0v-1 M12 18v4"
	strike  = " M3 3l18 18"
)

var icons = map[string]Icon{
	"speaker": {D: speaker},
	// Struck through as mic-off is. The waves stay: without them the
	// speaker is too small to read as one.
	"speaker-off":   {D: speaker + strike},
	"headset":       {D: headset},
	"headset-off":   {D: headset + strike},
	"camera":        {D: camera},
	"camera-off":    {D: camera + " M2 2l20 20"},
	"pause":         {D: "M8 5v14 M16 5v14"},
	"play":          {D: "M7 4.5v15l12.5-7.5z", Filled: true},
	"previous":      {D: "M19 19.5L9 12l10-7.5v15z M5 19V5", Filled: true},
	"next":          {D: "M5 4.5L15 12 5 19.5v-15z M19 5v14", Filled: true},
	"fade-to-black": {D: "M12 3a9 9 0 1 1 0 18a9 9 0 1 1 0-18z", Solid: "M12 3a9 9 0 0 0 0 18z"},
	"mic":           {D: mic},
	"mic-off":       {D: mic + strike},
}

// iconFiles holds the SVG files of the icons that are not paths in this
// file. Each file keeps its licence in a comment: svgicon keeps only the
// paths, so no comment reaches a face. THIRD_PARTY_NOTICES.md lists the
// sources.
//
//go:embed icons/*.svg
var iconFiles embed.FS

// logos fill their whole grid. They get a margin of LogoMargin, so they
// have the room of a line icon. The optical balance of a logo is in its
// file: a wide, flat logo has a tighter viewBox, so it shows larger.
var logos = map[string]bool{
	"google": true, "disc": true, "nintendo-switch": true, "pc": true, "steam": true,
	"bluray": true, "sky": true, "playstation": true, "dvd": true,
}

// LogoMargin is the grid of a logo, as a part of the viewBox of its file.
const LogoMargin = 28.0 / 24

// fileIcons reads the icons of iconFiles. A bad file is a bug of tally,
// so it panics; a test reads them all.
func fileIcons() map[string]Icon {
	out := map[string]Icon{}
	for _, n := range iconNames {
		if _, ok := icons[n]; ok {
			continue
		}
		data, err := iconFiles.ReadFile("icons/" + n + ".svg")
		if err != nil {
			panic("theme: no icon file for " + n)
		}
		p, err := svgicon.Parse(data)
		if err != nil {
			panic("theme: icon " + n + ": " + err.Error())
		}
		i := Icon{D: p.D, Solid: p.Solid, ViewBox: p.ViewBox}
		if logos[n] {
			i.ViewBox = Grow(i.ViewBox, LogoMargin)
		}
		out[n] = i
	}
	return out
}

// Grow gives a grid f times as large, with the same centre. The zero
// grid is the 24-unit grid. The grid is square: the larger side.
func Grow(vb [4]float64, f float64) [4]float64 {
	if vb == ([4]float64{}) {
		vb = [4]float64{0, 0, 24, 24}
	}
	side := max(vb[2], vb[3]) * f
	cx, cy := vb[0]+vb[2]/2, vb[1]+vb[3]/2
	return [4]float64{cx - side/2, cy - side/2, side, side}
}

// allIcons is the icons and the file icons. It does not change.
var allIcons = func() map[string]Icon {
	out := fileIcons()
	maps.Copy(out, icons)
	return out
}()

// IconNames gives the built-in icon names in their fixed order.
func IconNames() []string { return append([]string(nil), iconNames...) }

// IconOf gives a built-in icon. ok is false for an unknown name.
func IconOf(name string) (i Icon, ok bool) {
	i, ok = allIcons[name]
	return i, ok
}
