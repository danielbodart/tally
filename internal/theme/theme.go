// Package theme holds the "Broadcast desk" design tokens and the built-in
// icons: plain data, copied from src/render/theme.ts and
// src/render/icons.ts. The config checks tone and icon names against it,
// and the templates draw with it. The order of the names is part of the
// contract: the config's error messages list them in this order.
//
// The approved mockup draws a key at 182 px; the real key is 120 px, so
// its sizes are scaled by 120/182 and then raised where the text was too
// small to read on the 14 mm key.
package theme

// FontFamily is the family name in the SVG text elements.
const FontFamily = "Barlow Condensed"

// Tone is one key's colours: background, icon, label and state word.
type Tone struct {
	BG, Icon, Label, Sub string
}

// toneNames is the order of the tones in error messages.
var toneNames = []string{"idle", "active", "on", "live", "alert", "dim", "pending"}

var tones = map[string]Tone{
	"idle":   {BG: "#26282C", Icon: "#E9EAEC", Label: "#F4F4F5", Sub: "#A5A8AE"},
	"active": {BG: "#2BD46A", Icon: "#07130B", Label: "#07130B", Sub: "#07130B"},
	"on":     {BG: "#FFB000", Icon: "#1A1200", Label: "#1A1200", Sub: "#1A1200"},
	"live":   {BG: "#26282C", Icon: "#E9EAEC", Label: "#F4F4F5", Sub: "#4BE08A"},
	"alert":  {BG: "#D61F26", Icon: "#FFFFFF", Label: "#FFFFFF", Sub: "#FFFFFF"},
	// Not in the mockup. "Closed" and "offline": the idle key, faded.
	"dim": {BG: "#1B1C1F", Icon: "#5C5F66", Label: "#7A7D84", Sub: "#5C5F66"},
	// Not in the mockup. A transition in progress: the idle key, red word.
	"pending": {BG: "#26282C", Icon: "#E9EAEC", Label: "#F4F4F5", Sub: "#FF5A5F"},
}

// ToneNames gives the tone names in their fixed order.
func ToneNames() []string { return append([]string(nil), toneNames...) }

// ToneOf gives the colours of a tone. ok is false for an unknown name.
func ToneOf(name string) (t Tone, ok bool) {
	t, ok = tones[name]
	return t, ok
}

// OnImage is the colours of a key on a background image, such as a cover.
var OnImage = Tone{BG: "#000000", Icon: "#F4F4F5", Label: "#F4F4F5", Sub: "#D5D7DB"}

// Warn is the colour of the short warning a failed command shows.
const Warn = "#FFB000"

// Key holds the fixed values of a key face, in the 120 px design space.
// The sizes that a config can change are in Layout.
var Key = struct {
	Size           int
	Outside        string  // outside the rounded corners; the bezel covers most of it
	LetterSpacing  float64 // em
	CapHeightRatio float64 // Barlow's caps are 0.7 em
}{Size: 120, Outside: "#000000", LetterSpacing: 0.04, CapHeightRatio: 0.7}

// LCD holds the fixed values of the LCD strip above the dials: its size
// and colours. The sizes that a config can change are in Layout.
var LCD = struct {
	Width, Height, Segment            int
	BG, Separator, Text, Muted, Track string
	Level, Alert, Left, Right         string
	// The captions: the weight and the letter spacing in em.
	CaptionWeight        int
	CaptionLetterSpacing float64
}{
	Width: 800, Height: 100, Segment: 200,
	BG: "#050506", Separator: "#1E1F22", Text: "#F4F4F5", Muted: "#A5A8AE", Track: "#26282C",
	Level: "#2BD46A", Alert: "#D61F26", Left: "#4DA3FF", Right: "#FFB000",
	CaptionWeight: 600, CaptionLetterSpacing: 0.08,
}

// Now holds the colours of the now-playing panel.
var Now = struct {
	Dim, Fill string
}{Dim: "#5C5F66", Fill: "#4DA3FF"}

// Weights are the font weights in the binary: Barlow Condensed 500, 600
// and 700.
var Weights = [...]int{500, 600, 700}

// Layout holds the sizes, spaces and weights of the faces and panels.
// The optional "theme" object of the config changes them. Defaults gives
// the design. The values are in px of the design space: a key is 120 px
// and a panel is 200 x 100 px.
type Layout struct {
	Key   KeyLayout
	Panel PanelLayout
}

// KeyLayout holds the sizes of a key face.
type KeyLayout struct {
	// Icon is the size of the icon. Two lines of label make it smaller.
	Icon float64
	// Label is the largest label size. MinLabel is the smallest size
	// that FitLabel tries, in steps of 0.5.
	Label, MinLabel float64
	// Sub is the size of the state word. It is never larger than the label.
	Sub float64
	// StrokeWidth is in icon units: icons are 24-unit stroke icons.
	StrokeWidth float64
	// Padding is the space from each edge of the face to the content.
	Padding float64
	// IconToLabel and LabelToSub are the spaces between the parts, from
	// cap top to cap bottom.
	IconToLabel, LabelToSub float64
	// LinePitch is the distance between two label lines, in em.
	LinePitch float64
	// Radius is the corner radius of the face.
	Radius float64
	// The weights of the label and of the state word. On a cover, each
	// is one step heavier, up to 700.
	LabelWeight, SubWeight int
}

// PanelLayout holds the sizes of the LCD panels.
type PanelLayout struct {
	// PadX and PadY are the space from the panel edges to the content.
	PadX, PadY float64
	// Caption is the size of the captions: the labels, the sources and
	// the badges. Big is the size of the level figure. Value is the size
	// of the balance figures.
	Caption, Big, Value float64
	// Bar is the height of the level and balance bars. Marker is the
	// diameter of the balance marker.
	Bar, Marker float64
	// Now is the now-playing panel.
	Now NowLayout
}

// NowLayout holds the sizes of the now-playing panel.
type NowLayout struct {
	// PadX is the space from the left and right edges.
	PadX float64
	// Title, Artist and Tag are the text sizes. Tag is the PAUSED tag.
	Title, Artist, Tag float64
	// Bar is the height of the progress bar.
	Bar float64
}

// Defaults gives the layout of the design.
func Defaults() Layout {
	return Layout{
		Key: KeyLayout{
			Icon: 40, Label: 17, MinLabel: 12, Sub: 13, StrokeWidth: 2.25,
			Padding: 8, IconToLabel: 11, LabelToSub: 8, LinePitch: 1.05, Radius: 7,
			LabelWeight: 600, SubWeight: 500,
		},
		Panel: PanelLayout{
			PadX: 18, PadY: 14, Caption: 13, Big: 30, Value: 22, Bar: 6, Marker: 16,
			Now: NowLayout{PadX: 16, Title: 19, Artist: 15, Tag: 11, Bar: 3},
		},
	}
}

// Icon is a path on a 24-unit grid. Stroke icons get round caps and
// joins. A filled icon is filled and stroked. Solid is a second path that
// is always filled in the icon's colour.
type Icon struct {
	D      string
	Filled bool
	Solid  string
}

// iconNames is the order of the icons in error messages.
var iconNames = []string{
	"speaker", "speaker-off", "headset", "headset-off", "camera", "camera-off",
	"pause", "play", "previous", "next", "fade-to-black", "mic", "mic-off",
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

// IconNames gives the built-in icon names in their fixed order.
func IconNames() []string { return append([]string(nil), iconNames...) }

// IconOf gives a built-in icon. ok is false for an unknown name.
func IconOf(name string) (i Icon, ok bool) {
	i, ok = icons[name]
	return i, ok
}
