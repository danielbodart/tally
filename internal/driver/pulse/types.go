package pulse

// Recording tells if a program records from an input of the server.
type Recording struct {
	// On tells that a program records. The rule is the rule of the mic
	// indicator of GNOME Shell, so the deck and the top bar agree.
	On bool
	// App is the application.name of the stream that the key names, or
	// "" when the stream has none.
	App string
}

// Inputs is the inputs (sources) of the server.
type Inputs struct {
	// Known tells that there is a connection to the server. When it is
	// false, the other fields are empty.
	Known bool
	// Default is the name of the default input.
	Default string
	// Names are the names of all inputs, monitors too, in the order of
	// the server.
	Names []string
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

// Has tells if an input with this name is there.
func (in Inputs) Has(name string) bool {
	for _, n := range in.Names {
		if n == name {
			return true
		}
	}
	return false
}
