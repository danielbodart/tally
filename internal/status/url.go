package status

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Hostname gives the host of a URL as JavaScript's new URL(url).hostname
// gives it (WHATWG URL rules). ok is false when the URL does not parse.
// It reads only as much of the URL as the host needs.
//
// The domain to ASCII step is smaller than UTS 46: it lowers the case,
// maps full-width forms and the ideographic full stops, and encodes each
// label with Punycode. It does not normalise (NFC) or apply the other
// mappings of UTS 46. Hosts of that kind are rare in a media URL, and a
// host map key would have to be in Punycode to match one.
func Hostname(raw string) (string, bool) {
	// Leading and trailing C0 controls and spaces go; tabs and line ends
	// go from anywhere.
	s := strings.TrimFunc(raw, func(r rune) bool { return r <= 0x20 })
	s = strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(s)

	colon := strings.IndexByte(s, ':')
	if colon <= 0 || !isScheme(s[:colon]) {
		return "", false // no base URL, so a relative URL fails
	}
	scheme := strings.ToLower(s[:colon])
	rest := s[colon+1:]

	switch scheme {
	case "http", "https", "ws", "wss", "ftp":
		// Any number of slashes or backslashes before the authority.
		rest = strings.TrimLeft(rest, `/\`)
		return special(authority(rest, true))
	case "file":
		if !(strings.HasPrefix(rest, "//") || strings.HasPrefix(rest, `\\`) ||
			strings.HasPrefix(rest, `/\`) || strings.HasPrefix(rest, `\/`)) {
			return "", true
		}
		host := authorityEnd(rest[2:], true)
		if host == "" {
			return "", true
		}
		h, ok := domain(host)
		if !ok {
			return "", false
		}
		if h == "localhost" {
			h = ""
		}
		return h, true
	}
	if !strings.HasPrefix(rest, "//") {
		return "", true // an opaque path: no host
	}
	return opaque(authority(rest[2:], false))
}

func isScheme(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
		case i > 0 && (c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.'):
		default:
			return false
		}
	}
	return true
}

// authorityEnd gives the text up to the first /, ?, # (and \ for a
// special scheme).
func authorityEnd(s string, special bool) string {
	end := "/?#"
	if special {
		end += `\`
	}
	if i := strings.IndexAny(s, end); i >= 0 {
		return s[:i]
	}
	return s
}

// authority gives the host and port part: the user information before
// the last @ goes.
func authority(s string, special bool) string {
	a := authorityEnd(s, special)
	if i := strings.LastIndexByte(a, '@'); i >= 0 {
		a = a[i+1:]
	}
	return a
}

// splitPort takes a port off a host. A port must be digits up to 65535.
func splitPort(hp string) (host string, ok bool) {
	inBrackets := false
	for i := 0; i < len(hp); i++ {
		switch hp[i] {
		case '[':
			inBrackets = true
		case ']':
			inBrackets = false
		case ':':
			if inBrackets {
				continue
			}
			port := hp[i+1:]
			for j := 0; j < len(port); j++ {
				if port[j] < '0' || port[j] > '9' {
					return "", false
				}
			}
			if port != "" {
				if v, err := strconv.ParseUint(port, 10, 64); err != nil || v > 65535 {
					return "", false
				}
			}
			return hp[:i], true
		}
	}
	return hp, true
}

func special(hp string) (string, bool) {
	host, ok := splitPort(hp)
	if !ok || host == "" {
		return "", false
	}
	if strings.HasPrefix(host, "[") {
		return ipv6(host)
	}
	return domain(host)
}

func opaque(hp string) (string, bool) {
	host, ok := splitPort(hp)
	if !ok {
		return "", false
	}
	if strings.HasPrefix(host, "[") {
		return ipv6(host)
	}
	for _, r := range host {
		if strings.ContainsRune("\x00\t\n\r #/:<>?@[\\]^|", r) {
			return "", false
		}
	}
	// The host keeps its case; non-ASCII is percent-encoded.
	var b strings.Builder
	for i := 0; i < len(host); i++ {
		c := host[i]
		if c < 0x20 || c >= 0x7f {
			b.WriteString("%" + strings.ToUpper(strconv.FormatUint(uint64(c), 16)))
		} else {
			b.WriteByte(c)
		}
	}
	return b.String(), true
}

// ipv6 checks a bracketed IPv6 address roughly and gives it lower case.
// The exact compression of the WHATWG serialiser is not copied: an IPv6
// host never has a site name.
func ipv6(host string) (string, bool) {
	if !strings.HasSuffix(host, "]") {
		return "", false
	}
	inner := host[1 : len(host)-1]
	if inner == "" || strings.Trim(inner, "0123456789abcdefABCDEF:.") != "" {
		return "", false
	}
	return "[" + strings.ToLower(inner) + "]", true
}

// percentDecode decodes %XX; a % without two hex digits stays.
func percentDecode(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var b []byte
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
			v, _ := strconv.ParseUint(s[i+1:i+3], 16, 8)
			b = append(b, byte(v))
			i += 2
			continue
		}
		b = append(b, s[i])
	}
	return string(b)
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// domain is the host parser of a special scheme: percent-decode, domain
// to ASCII, forbidden code points, then IPv4 if the last label is a number.
func domain(host string) (string, bool) {
	d := percentDecode(host)
	if !utf8.ValidString(d) {
		d = strings.ToValidUTF8(d, "\uFFFD")
	}
	ascii, ok := toASCII(d)
	if !ok || ascii == "" {
		return "", false
	}
	for i := 0; i < len(ascii); i++ {
		c := ascii[i]
		if c <= 0x20 || c == 0x7f || strings.IndexByte("#%/:<>?@[\\]^|", c) >= 0 {
			return "", false
		}
	}
	if endsInNumber(ascii) {
		return ipv4(ascii)
	}
	return ascii, true
}

// toASCII lowers the case and encodes non-ASCII labels with Punycode.
func toASCII(s string) (string, bool) {
	var mapped strings.Builder
	for _, r := range s {
		switch {
		case r == '\u3002' || r == '\uFF0E' || r == '\uFF61':
			r = '.'
		case r >= '\uFF01' && r <= '\uFF5E':
			r = r - 0xFF01 + '!'
		case r == '\u00AD' || r == '\u200B' || r == '\u2060' || r == '\uFEFF':
			continue // UTS 46 ignores these
		case r == utf8.RuneError:
			return "", false
		}
		mapped.WriteRune(unicode.ToLower(r))
	}
	labels := strings.Split(mapped.String(), ".")
	for i, l := range labels {
		if isASCII(l) {
			if strings.HasPrefix(l, "xn--") && !validPunycode(l[4:]) {
				return "", false
			}
			continue
		}
		enc, ok := punycode(l)
		if !ok {
			return "", false
		}
		labels[i] = "xn--" + enc
	}
	return strings.Join(labels, "."), true
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func validPunycode(s string) bool {
	return s != ""
}

// punycode encodes a label as RFC 3492 says.
func punycode(label string) (string, bool) {
	const (
		base, tMin, tMax, skew, damp = 36, 1, 26, 38, 700
		initialBias, initialN        = 72, 128
	)
	runes := []rune(label)
	var out []byte
	for _, r := range runes {
		if r < 0x80 {
			out = append(out, byte(r))
		}
	}
	b := len(out)
	h := b
	if b > 0 {
		out = append(out, '-')
	}
	digit := func(d int) byte {
		if d < 26 {
			return byte('a' + d)
		}
		return byte('0' + d - 26)
	}
	adapt := func(delta, points int, first bool) int {
		if first {
			delta /= damp
		} else {
			delta /= 2
		}
		delta += delta / points
		k := 0
		for delta > ((base-tMin)*tMax)/2 {
			delta /= base - tMin
			k += base
		}
		return k + (base-tMin+1)*delta/(delta+skew)
	}
	n, delta, bias := initialN, 0, initialBias
	for h < len(runes) {
		m := int(^uint(0) >> 1)
		for _, r := range runes {
			if int(r) >= n && int(r) < m {
				m = int(r)
			}
		}
		if (m-n)*(h+1) < 0 {
			return "", false
		}
		delta += (m - n) * (h + 1)
		n = m
		for _, r := range runes {
			if int(r) < n {
				delta++
			}
			if int(r) == n {
				q := delta
				for k := base; ; k += base {
					t := k - bias
					if t < tMin {
						t = tMin
					} else if t > tMax {
						t = tMax
					}
					if q < t {
						break
					}
					out = append(out, digit(t+(q-t)%(base-t)))
					q = (q - t) / (base - t)
				}
				out = append(out, digit(q))
				bias = adapt(delta, h+1, h == b)
				delta = 0
				h++
			}
		}
		delta++
		n++
	}
	return string(out), true
}

// endsInNumber tells if the last label (after one trailing empty label)
// is a number, so the host is an IPv4 address.
func endsInNumber(host string) bool {
	parts := strings.Split(host, ".")
	if parts[len(parts)-1] == "" {
		if len(parts) == 1 {
			return false
		}
		parts = parts[:len(parts)-1]
	}
	last := parts[len(parts)-1]
	if last != "" && strings.Trim(last, "0123456789") == "" {
		return true
	}
	_, ok := ipv4Number(last)
	return ok
}

// ipv4Number reads a decimal, 0x hex or 0 octal part.
func ipv4Number(s string) (uint64, bool) {
	if s == "" {
		return 0, false
	}
	base := 10
	switch {
	case len(s) >= 2 && (s[:2] == "0x" || s[:2] == "0X"):
		s, base = s[2:], 16
	case len(s) >= 2 && s[0] == '0':
		s, base = s[1:], 8
	}
	if s == "" {
		return 0, true
	}
	v, err := strconv.ParseUint(s, base, 64)
	if err != nil {
		if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
			return 1 << 40, true // too large for any part
		}
		return 0, false
	}
	return v, true
}

func ipv4(host string) (string, bool) {
	parts := strings.Split(host, ".")
	if parts[len(parts)-1] == "" && len(parts) > 1 {
		parts = parts[:len(parts)-1]
	}
	if len(parts) > 4 {
		return "", false
	}
	nums := make([]uint64, len(parts))
	for i, p := range parts {
		v, ok := ipv4Number(p)
		if !ok {
			return "", false
		}
		nums[i] = v
	}
	for _, v := range nums[:len(nums)-1] {
		if v > 255 {
			return "", false
		}
	}
	last := nums[len(nums)-1]
	if last >= 1<<(8*(5-len(nums))) {
		return "", false
	}
	addr := last
	for i, v := range nums[:len(nums)-1] {
		addr += v << (8 * (3 - i))
	}
	return strconv.FormatUint(addr>>24&255, 10) + "." + strconv.FormatUint(addr>>16&255, 10) + "." +
		strconv.FormatUint(addr>>8&255, 10) + "." + strconv.FormatUint(addr&255, 10), true
}
