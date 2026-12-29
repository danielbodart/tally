package camuse

// Use tells if a program uses a camera.
type Use struct {
	// On tells that a program uses the camera: over PipeWire, or with
	// the V4L2 device open.
	On bool
	// App is the name of the program, or "" when it has none.
	App string
}
