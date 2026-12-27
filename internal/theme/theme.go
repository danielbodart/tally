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

// Key holds the sizes of a key face, in the 120 px design space.
var Key = struct {
	Size, Radius   int
	Outside        string // outside the rounded corners; the bezel covers most of it
	Icon           int
	StrokeWidth    float64 // icon units: icons are 24-unit stroke icons
	LabelSize      float64
	LabelWeight    int
	SubSize        float64
	SubWeight      int
	LetterSpacing  float64 // em
	Padding        int
	IconToLabel    float64
	LabelToSub     float64
	LinePitch      float64
	MinLabel       float64
	CapHeightRatio float64 // Barlow's caps are 0.7 em
}{
	Size: 120, Radius: 7, Outside: "#000000", Icon: 40, StrokeWidth: 2.25,
	LabelSize: 17, LabelWeight: 600, SubSize: 13, SubWeight: 500,
	LetterSpacing: 0.04, Padding: 8,
	IconToLabel: 11, LabelToSub: 8, LinePitch: 1.05, MinLabel: 12,
	CapHeightRatio: 0.7,
}

// TextStyle is a size, a weight and a letter spacing in em.
type TextStyle struct {
	Size          float64
	Weight        int
	LetterSpacing float64
}

// LCD holds the tokens of the LCD strip above the dials.
var LCD = struct {
	Width, Height, Segment            int
	BG, Separator, Text, Muted, Track string
	Level, Alert, Left, Right         string
	PadX, PadY                        float64
	Caption, Big, Value               TextStyle
	Bar, Marker                       float64
}{
	Width: 800, Height: 100, Segment: 200,
	BG: "#050506", Separator: "#1E1F22", Text: "#F4F4F5", Muted: "#A5A8AE", Track: "#26282C",
	Level: "#2BD46A", Alert: "#D61F26", Left: "#4DA3FF", Right: "#FFB000",
	PadX: 18, PadY: 14,
	Caption: TextStyle{Size: 13, Weight: 600, LetterSpacing: 0.08},
	Big:     TextStyle{Size: 30, Weight: 700},
	Value:   TextStyle{Size: 22, Weight: 700},
	Bar:     6, Marker: 16,
}

// Now holds the tokens of the now-playing panel.
var Now = struct {
	PadX, Title, Artist, Bar, Tag float64
	Dim, Fill                     string
}{PadX: 16, Title: 19, Artist: 15, Bar: 3, Tag: 11, Dim: "#5C5F66", Fill: "#4DA3FF"}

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
