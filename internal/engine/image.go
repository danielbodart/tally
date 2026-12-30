package engine

// The images of the faces: the album covers from the art cache.

// image gives the data URI of an image that the art cache has, or "".
func (e *Engine) image(url string) string {
	if url == "" || e.d.Art == nil {
		return ""
	}
	uri, _ := e.d.Art.Peek(url)
	return uri
}

// loadImage loads an image that the art cache does not have yet, and
// calls loaded on the loop when it came.
func (e *Engine) loadImage(url string, loaded func(url string)) {
	if url == "" || e.d.Art == nil {
		return
	}
	if _, ok := e.d.Art.Peek(url); ok {
		return
	}
	e.d.Art.Get(url, func(uri string) {
		e.post(func() {
			if uri != "" {
				loaded(url)
			}
		})
	})
}
