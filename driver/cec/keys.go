package cec

import (
	"errors"
	"strconv"
	"strings"
)

// Key is a remote key of User Control Pressed (the CEC "UI command").
type Key byte

// The keys that have a name.
const (
	KeySelect       Key = 0x00
	KeyUp           Key = 0x01
	KeyDown         Key = 0x02
	KeyLeft         Key = 0x03
	KeyRight        Key = 0x04
	KeyRootMenu     Key = 0x09
	KeyBack         Key = 0x0d
	KeyDigit0       Key = 0x20
	KeyChannelUp    Key = 0x30
	KeyChannelDown  Key = 0x31
	KeyPower        Key = 0x40
	KeyVolumeUp     Key = 0x41
	KeyVolumeDown   Key = 0x42
	KeyMute         Key = 0x43
	KeyPlay         Key = 0x44
	KeyStop         Key = 0x45
	KeyPause        Key = 0x46
	KeyRewind       Key = 0x48
	KeyFastForward  Key = 0x49
	KeyForward      Key = 0x4b
	KeyBackward     Key = 0x4c
	KeyPausePlay    Key = 0x61
	KeyPowerToggle  Key = 0x6b
	KeyPowerOff     Key = 0x6c
	KeyPowerOn      Key = 0x6d
	KeyInputSelect  Key = 0x34
	KeyDisplayInfo  Key = 0x35
	KeyContentsMenu Key = 0x0b
)

// keyNames are the names of ParseKey, in the order of the error message.
var keyNames = []struct {
	name string
	key  Key
}{
	{"select", KeySelect}, {"up", KeyUp}, {"down", KeyDown}, {"left", KeyLeft}, {"right", KeyRight},
	{"menu", KeyRootMenu}, {"contents", KeyContentsMenu}, {"back", KeyBack},
	{"channel-up", KeyChannelUp}, {"channel-down", KeyChannelDown}, {"input", KeyInputSelect}, {"info", KeyDisplayInfo},
	{"power", KeyPower}, {"power-toggle", KeyPowerToggle}, {"power-on", KeyPowerOn}, {"power-off", KeyPowerOff},
	{"volume-up", KeyVolumeUp}, {"volume-down", KeyVolumeDown}, {"mute", KeyMute},
	{"play", KeyPlay}, {"stop", KeyStop}, {"pause", KeyPause}, {"play-pause", KeyPausePlay},
	{"rewind", KeyRewind}, {"fast-forward", KeyFastForward}, {"next", KeyForward}, {"previous", KeyBackward},
}

// ParseKey reads a key: a name such as "play" or "volume-up", a digit
// "0" to "9", or a code in hex such as "0x44".
func ParseKey(s string) (Key, error) {
	for _, k := range keyNames {
		if k.name == s {
			return k.key, nil
		}
	}
	if len(s) == 1 && s[0] >= '0' && s[0] <= '9' {
		return KeyDigit0 + Key(s[0]-'0'), nil
	}
	if h, ok := strings.CutPrefix(s, "0x"); ok {
		if n, err := strconv.ParseUint(h, 16, 8); err == nil && len(h) <= 2 {
			return Key(n), nil
		}
	}
	names := make([]string, 0, len(keyNames))
	for _, k := range keyNames {
		names = append(names, k.name)
	}
	return 0, errors.New("cec: unknown key " + strconv.Quote(s) + "; use 0 to 9, a code such as 0x44, or one of " +
		strings.Join(names, ", "))
}
