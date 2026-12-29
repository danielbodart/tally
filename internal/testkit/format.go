package testkit

import (
	"strconv"
	"strings"

	"github.com/danielbodart/tally/internal/theme"
	"github.com/danielbodart/tally/internal/view"
)

// KeyText gives a key view as one line of text: the kind, and then each
// field of the face that is not zero, as name=value. Text values are
// quoted. The text is for golden files, so it must not change for a view
// that is the same.
func KeyText(k view.Key) string {
	switch k.Kind {
	case view.KeyBlank:
		return "blank"
	case view.KeyCalibration:
		return "calibration" + area(k.Area)
	}
	f := k.Face
	var w fields
	w.word("face")
	if f.Icon != nil {
		w.add("icon", iconName(*f.Icon))
	}
	w.text("label", f.Label)
	if f.Lines[0] != "" {
		w.add("lines", strconv.Quote(f.Lines[0])+"|"+strconv.Quote(f.Lines[1]))
	}
	w.text("sub", f.Sub)
	w.text("subFallback", f.SubFallback)
	w.text("tone", f.Tone)
	w.flag("blink", f.Blink)
	w.flag("warn", f.Warn)
	w.text("reason", f.Reason)
	switch f.Badge {
	case view.BadgeBattery:
		b := f.Battery
		v := strconv.Itoa(b.Percent) + "%"
		if b.Charging {
			v += ",charging"
		}
		switch b.Level {
		case view.BatteryLow:
			v += ",low"
		case view.BatteryCritical:
			v += ",critical"
		}
		w.add("badge", "battery:"+v)
	case view.BadgeBluetooth:
		w.add("badge", "bluetooth")
	case view.BadgeHeadset:
		w.add("badge", "headset")
	case view.BadgePower:
		w.add("badge", "power")
	}
	w.num("hold", f.Hold)
	w.text("ringTone", f.RingTone)
	if f.HasBackground {
		w.add("background", strconv.Quote(f.Background.Image)+"@"+num(f.Background.Overlay))
	}
	return w.String() + area(k.Area)
}

// PanelText gives a panel view as one line of text, as KeyText does.
func PanelText(p view.Panel) string {
	var w fields
	switch p.Kind {
	case view.PanelBlank:
		w.word("blank")
	case view.PanelLevel:
		l := p.Level
		w.word("level")
		w.text("label", l.Label)
		if l.HasValue {
			w.add("value", num(l.Value))
		}
		w.flag("muted", l.Muted)
		w.flag("badge", l.Badge)
		w.text("color", l.Color)
	case view.PanelBalance:
		b := p.Balance
		w.word("balance")
		w.text("left", b.Left)
		w.text("right", b.Right)
		if b.HasPosition {
			w.add("position", num(b.Position))
		}
		w.text("leftColor", b.LeftColor)
		w.text("rightColor", b.RightColor)
	case view.PanelNowPlaying:
		w.word("now-playing")
		if !p.NowPlaying.HasTrack {
			w.word("none")
			break
		}
		t := p.NowPlaying.Track
		w.text("status", t.Status)
		w.text("source", t.Source)
		w.text("title", t.Title)
		w.text("artist", t.Artist)
		if t.HasProgress {
			w.add("progress", num(t.Progress))
		}
	case view.PanelCalibration:
		w.word("calibration")
		w.add("index", strconv.Itoa(p.Calibration.Index))
	default:
		// The panels of the configuration mode: only the kind.
		w.word("mode-panel-" + strconv.Itoa(int(p.Kind)))
	}
	w.flag("warn", p.Warn)
	w.flag("last", p.Last)
	return w.String()
}

type fields struct{ parts []string }

func (w *fields) word(s string)   { w.parts = append(w.parts, s) }
func (w *fields) add(k, v string) { w.parts = append(w.parts, k+"="+v) }
func (w *fields) String() string  { return strings.Join(w.parts, " ") }
func (w *fields) flag(k string, on bool) {
	if on {
		w.word(k)
	}
}

func (w *fields) text(k, v string) {
	if v != "" {
		w.add(k, strconv.Quote(v))
	}
}

func (w *fields) num(k string, v float64) {
	if v != 0 {
		w.add(k, num(v))
	}
}

func num(v float64) string { return strconv.FormatFloat(v, 'g', 6, 64) }

func area(a view.KeyArea) string {
	if a == (view.KeyArea{}) {
		return ""
	}
	return " area=" + strconv.Itoa(a.Inset) + "," + strconv.Itoa(a.X) + "," + strconv.Itoa(a.Y)
}

// iconName gives the name of a built-in icon, or "custom".
func iconName(i theme.Icon) string {
	for _, n := range theme.IconNames() {
		if b, ok := theme.IconOf(n); ok && b == i {
			return n
		}
	}
	return "custom"
}
