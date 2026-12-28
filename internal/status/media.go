package status

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/danielbodart/tally/internal/config"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/view"
)

// The built-in "media" status: what the last active player plays, as one
// tab-separated line, for the media key and the now-playing panel alike.
// With a native media provider, the line comes from MPRIS. Without one,
// it comes from playerctl and busctl, as in the TS.

// MediaFormat is the playerctl format of the "media" status: status,
// player, URL, title, artist, position (µs), length (µs), cover URL.
const MediaFormat = "{{status}}\t{{playerName}}\t{{xesam:url}}\t{{title}}\t{{artist}}\t{{position}}\t{{mpris:length}}\t{{mpris:artUrl}}"

// MediaArgv gives the playerctl command of the "media" status.
func MediaArgv() []string {
	return []string{"playerctl", "--player", "playerctld", "metadata", "--format", MediaFormat}
}

// PlayerNamesArgv gives the busctl command that asks playerctld for its
// players, the active one first.
func PlayerNamesArgv() []string {
	return []string{"busctl", "--user", "get-property", "org.mpris.MediaPlayer2.playerctld",
		"/org/mpris/MediaPlayer2", "com.github.altdesktop.playerctld", "PlayerNames"}
}

var (
	firstPlayerRE = regexp.MustCompile(`"org\.mpris\.MediaPlayer2\.([^"]+)"`)
	instanceRE    = regexp.MustCompile(`\.instance[_0-9]+$`)
)

// FirstPlayer gives the first name in busctl's answer, as playerctl names
// players: `as 2 "org.mpris.MediaPlayer2.spotify" ...` gives "spotify";
// "firefox.instance_1_42" gives "firefox".
func FirstPlayer(busctl string) (string, bool) {
	m := firstPlayerRE.FindStringSubmatch(busctl)
	if m == nil {
		return "", false
	}
	return instanceRE.ReplaceAllString(m[1], ""), true
}

// MediaStatus runs the "media" status with playerctl and busctl.
// playerctld names itself as the player, so the real name comes from its
// property PlayerNames, whose first entry is the active player.
func MediaStatus(r provider.Runner) provider.Result {
	res := r.Run(MediaArgv())
	if res.Code != 0 {
		return res
	}
	lines := strings.Split(res.Stdout, "\n")
	fields := strings.Split(lines[0], "\t")
	if len(fields) > 1 && fields[1] == "playerctld" {
		names := r.Run(PlayerNamesArgv())
		fields[1] = ""
		if names.Code == 0 {
			fields[1], _ = FirstPlayer(names.Stdout)
		}
		lines[0] = strings.Join(fields, "\t")
	}
	res.Stdout = strings.Join(lines, "\n")
	return res
}

// noTabs keeps a field in its place: a tab or a line end becomes a space.
var noTabs = strings.NewReplacer("\t", " ", "\n", " ", "\r", " ")

// MediaLine makes the 8-field tab line of the "media" status from a
// native track, as playerctl's format gave it. A position or a length
// that is not known is empty.
func MediaLine(t provider.MediaTrack) string {
	us := func(v int64) string {
		if v < 0 {
			return ""
		}
		return strconv.FormatInt(v, 10)
	}
	f := []string{t.Status, t.Player, t.URL, t.Title, t.Artist, us(t.Position), us(t.Length), t.ArtURL}
	for i := range f {
		f[i] = noTabs.Replace(f[i])
	}
	return strings.Join(f, "\t") + "\n"
}

// NoPlayer is the stderr of the "media" status when no player runs, as
// playerctl says it.
const NoPlayer = "No players found"

// NativeMedia runs the "media" status with a native media provider. No
// player gives code 1 and NoPlayer, as playerctl did.
func NativeMedia(ctx context.Context, m provider.Media) provider.Result {
	t, ok, err := m.Now(ctx)
	switch {
	case err != nil:
		return provider.Result{Code: 1, Stderr: err.Error()}
	case !ok:
		return provider.Result{Code: 1, Stderr: NoPlayer}
	}
	return provider.Result{Stdout: MediaLine(t)}
}

// Run runs a status: a command, or the built-in "media". m may be nil:
// then "media" runs playerctl and busctl.
func Run(ctx context.Context, s config.Status, r provider.Runner, m provider.Media) provider.Result {
	switch {
	case !s.Media:
		return r.Run(s.Argv)
	case m != nil:
		return NativeMedia(ctx, m)
	}
	return MediaStatus(r)
}

// Show gives the command of a status for the log. The native "media"
// status shows as "media".
func Show(s config.Status, m provider.Media) []string {
	switch {
	case !s.Media:
		return s.Argv
	case m != nil:
		return []string{"media"}
	}
	return MediaArgv()
}

func ptr(s string) *string { return &s }

// mediaFaces are the faces of the media key's states.
var mediaFaces = map[string]config.Face{
	"playing": {Icon: config.BuiltinIcon("pause"), IconName: "pause", Sub: ptr("Playing")},
	"paused":  {Icon: config.BuiltinIcon("play"), IconName: "play", Sub: ptr("Paused")},
	"stopped": {Icon: config.BuiltinIcon("play"), IconName: "play", Sub: ptr("Stopped")},
	"none":    {Icon: config.BuiltinIcon("play"), IconName: "play", Label: ptr("Media"), Sub: ptr("No player"), Tone: "dim"},
}

// atemFaces are the faces of the ATEM key's states.
var atemFaces = map[provider.FadeState]config.Face{
	provider.FadeLive:       {Sub: ptr("Live"), Tone: "idle"},
	provider.FadeBlack:      {Sub: ptr("Black"), Tone: "alert"},
	provider.FadeTransition: {Sub: ptr("Fading"), Tone: "pending"},
	provider.FadeOffline:    {Sub: ptr("Offline"), Tone: "dim"},
}

// Merge gives a with each field that b has put over it.
func Merge(a, b config.Face) config.Face {
	if b.Icon != nil {
		a.Icon, a.IconName = b.Icon, b.IconName
	}
	if b.Label != nil {
		a.Label = b.Label
	}
	if b.Sub != nil {
		a.Sub = b.Sub
	}
	if b.Tone != "" {
		a.Tone = b.Tone
	}
	if b.BlinkSet {
		a.Blink = b.Blink
	} else if b.Blink {
		a.Blink = true
	}
	return a
}

// MediaFace gives the media key's face for a track (nil: no player) and a
// cover data URI ("" for none): the source as the label (the same the
// now-playing panel shows), the state's icon and word, and the cover
// behind it all when there is one. Later wins: the source, the key's own
// face, the state's built-in face, the key's face for the state.
func MediaFace(key *config.MediaKey, track *Track, cover string) view.Face {
	state := "none"
	source := "Media"
	if track != nil {
		state = track.Status
		if track.Source != "" {
			source = track.Source
		}
	}
	f := config.Face{Label: &source, Tone: "idle"}
	f = Merge(f, key.Face)
	f = Merge(f, mediaFaces[state])
	if s, ok := key.States.Lookup(state); ok {
		f = Merge(f, s)
	}
	face := view.Face{Icon: f.Icon, Tone: firstTone(f.Tone), Blink: f.Blink}
	if f.Label != nil {
		face.Label = *f.Label
	}
	if f.Sub != nil {
		face.Sub = *f.Sub
	}
	if key.Art && cover != "" && state != "none" {
		face.HasBackground = true
		face.Background = view.Background{Image: cover, Overlay: key.ArtOverlay}
	}
	return face
}

// AtemBase gives the ATEM key's base face: the fade-to-black icon and
// label, with the key's own face over them.
func AtemBase(key *config.AtemKey) config.Face {
	base := config.Face{Icon: config.BuiltinIcon("fade-to-black"), IconName: "fade-to-black", Label: ptr("Fade to black")}
	return Merge(base, key.Face)
}

// AtemFace gives the ATEM key's face for a fade state. A "default" state
// in the config is not used.
func AtemFace(key *config.AtemKey, state provider.FadeState) view.Face {
	base := AtemBase(key)
	s := atemFaces[state]
	if own, ok := key.States.Lookup(string(state)); ok {
		s = Merge(s, own)
	}
	return SelectFace(base, config.States{{Name: string(state), Face: s}}, string(state))
}
