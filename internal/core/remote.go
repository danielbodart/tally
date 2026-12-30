package core

// Caps are the abilities of a surface that an app can need.
type Caps struct {
	Touch    bool // a touchscreen that also reports a finger while it moves
	HardKeys bool // keys beside the screen
}

// Has tells if a surface with these abilities has all that needs has.
func (c Caps) Has(needs Caps) bool {
	return (c.Touch || !needs.Touch) && (c.HardKeys || !needs.HardKeys)
}

// The Linux codes of some keys of a remote.
const (
	KeyUp    uint16 = 103
	KeyLeft  uint16 = 105
	KeyRight uint16 = 106
	KeyDown  uint16 = 108
	KeyMenu  uint16 = 139
	KeyExit  uint16 = 174
	KeyPlay  uint16 = 207
	KeyOK    uint16 = 352
	KeyBack  uint16 = 412
)

// HardKey is a key of a remote: its name in the config, and its Linux code.
type HardKey struct {
	Name string
	Code uint16
}

// HardKeys are the keys that a remote can have.
var HardKeys = []HardKey{
	{"power", 116}, {"up", KeyUp}, {"down", KeyDown}, {"left", KeyLeft}, {"right", KeyRight}, {"ok", KeyOK},
	{"back", KeyBack}, {"exit", KeyExit}, {"home", 102}, {"menu", KeyMenu}, {"info", 358},
	{"volumeUp", 115}, {"volumeDown", 114}, {"mute", 113}, {"channelUp", 402}, {"channelDown", 403},
	{"play", KeyPlay}, {"pause", 119}, {"stop", 128}, {"record", 167}, {"rewind", 168}, {"forward", 159},
	{"red", 398}, {"green", 399}, {"yellow", 400}, {"blue", 401}, {"star", 364}, {"guide", 395}, {"dvr", 389},
}
