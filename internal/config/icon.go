package config

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/danielbodart/tally/look/svgicon"
	"github.com/danielbodart/tally/look/theme"
)

// The limits of an icon file. A PNG shows in the icon box, at most 100
// px, so a larger image only costs time on each draw.
const (
	maxPNGBytes = 512 * 1024
	maxPNGSide  = 512
)

var pngMagic = []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}

// fileIcon reads the icon of a file:// URL: an SVG in one colour, or a
// PNG. The check reads the file once; a change to the file shows after
// the config loads again.
func fileIcon(u string) (*theme.Icon, error) {
	path, err := filePath(u)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		var pe *os.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		return nil, fmt.Errorf("cannot read %s: %w", path, err)
	}
	defer f.Close()
	limit := max(svgicon.MaxBytes, maxPNGBytes)
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", path, err)
	}
	if bytes.HasPrefix(data, pngMagic) {
		return pngIcon(data)
	}
	i, err := svgicon.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &theme.Icon{D: i.D, Solid: i.Solid, ViewBox: i.ViewBox}, nil
}

func pngIcon(data []byte) (*theme.Icon, error) {
	if len(data) > maxPNGBytes {
		return nil, fmt.Errorf("the PNG is larger than %d KiB", maxPNGBytes/1024)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("bad PNG: %w", err)
	}
	if cfg.Width > maxPNGSide || cfg.Height > maxPNGSide {
		return nil, fmt.Errorf("the PNG is %dx%d px; the largest is %dx%d", cfg.Width, cfg.Height, maxPNGSide, maxPNGSide)
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		return nil, fmt.Errorf("bad PNG: %w", err)
	}
	return &theme.Icon{Image: "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)}, nil
}

// filePath gives the path of a file:// URL: the host is empty or
// "localhost", and %XX escapes decode, but not to a "/". It is not
// net/url, because the config package has no network part.
func filePath(u string) (string, error) {
	rest, ok := strings.CutPrefix(u, "file://")
	if !ok {
		return "", errors.New("not a file:// URL")
	}
	host, p, ok := strings.Cut(rest, "/")
	if !ok {
		return "", errors.New("a file:// URL has an absolute path")
	}
	if host != "" && host != "localhost" {
		return "", fmt.Errorf("a file:// URL has no host but localhost, not %q", host)
	}
	if strings.ContainsAny(p, "?#") {
		return "", errors.New("a file:// URL for an icon has no query and no fragment")
	}
	var b strings.Builder
	b.WriteByte('/')
	for i := 0; i < len(p); i++ {
		if p[i] != '%' {
			b.WriteByte(p[i])
			continue
		}
		if i+2 >= len(p) {
			return "", errors.New("bad % escape in the file:// URL")
		}
		v, err := strconv.ParseUint(p[i+1:i+3], 16, 8)
		if err != nil {
			return "", errors.New("bad % escape in the file:// URL")
		}
		if v == '/' || v == 0 {
			return "", errors.New("the file:// URL escapes a / or a NUL")
		}
		b.WriteByte(byte(v))
		i += 2
	}
	return b.String(), nil
}
