package sharerender

// SafeHref: render.ts kept a link only when new URL(href) parsed it as
// http, https or mailto, and wrote u.href, the WHATWG serialization. This
// is the part of the WHATWG URL parser those three schemes reach, with no
// base URL (relative links fail, as they did there).

import (
	"strconv"
	"strings"

	"golang.org/x/net/idna"
)

// SafeHref returns the normalized link when href is an absolute http(s) or
// mailto URL, and false for anything else (javascript:, file:, relative).
func SafeHref(href string) (string, bool) {
	s := jsTrim(href)
	if s == "" {
		return "", false
	}
	u, ok := parseURL(s)
	if !ok || !(strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "mailto:")) {
		return "", false
	}
	return u, true
}

// safeHTTPS keeps http(s) links only (images, video and link previews).
func safeHTTPS(href any) (string, bool) {
	h, ok := SafeHref(jsString(href))
	if !ok || !strings.HasPrefix(h, "http") {
		return "", false
	}
	return h, true
}

const upperHex = "0123456789ABCDEF"

// Percent-encode sets of the URL standard, beyond C0 controls and
// everything above U+007E, which every set has.
const (
	setC0       = ""
	setFragment = " \"<>`"
	setQuery    = " \"#<>"
	setSpecialQ = " \"#<>'"
	setPath     = " \"#<>?^`{}"
	setUserinfo = " \"#<>?^`{}/:;=@[\\]|"
)

func pctEncode(s, set string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c > 0x7E || strings.IndexByte(set, c) >= 0 {
			b.WriteByte('%')
			b.WriteByte(upperHex[c>>4])
			b.WriteByte(upperHex[c&15])
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func isASCIIAlpha(c byte) bool { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }
func isASCIIDigit(c byte) bool { return '0' <= c && c <= '9' }

// parseURL parses and serializes an absolute URL. Only the special schemes
// http and https, and non-special ones (mailto), are handled faithfully;
// other special schemes (ftp, ws, file) are refused, which is fine since
// SafeHref drops them anyway.
func parseURL(input string) (string, bool) {
	// Leading/trailing C0 controls and spaces go; tabs and newlines anywhere.
	input = strings.TrimFunc(input, func(r rune) bool { return r <= 0x20 })
	input = strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, input)

	// Scheme.
	if input == "" || !isASCIIAlpha(input[0]) {
		return "", false
	}
	i := 1
	for i < len(input) && (isASCIIAlpha(input[i]) || isASCIIDigit(input[i]) || strings.IndexByte("+-.", input[i]) >= 0) {
		i++
	}
	if i >= len(input) || input[i] != ':' {
		return "", false
	}
	scheme := strings.ToLower(input[:i])
	rest := input[i+1:]
	switch scheme {
	case "http", "https":
		return parseSpecial(scheme, rest)
	case "ftp", "ws", "wss", "file":
		return "", false
	}
	return parseNonSpecial(scheme, rest)
}

// splitQF splits off ?query and #fragment.
func splitQF(s string) (path string, query, frag *string) {
	if j := strings.IndexByte(s, '#'); j >= 0 {
		f := s[j+1:]
		frag, s = &f, s[:j]
	}
	if j := strings.IndexByte(s, '?'); j >= 0 {
		q := s[j+1:]
		query, s = &q, s[:j]
	}
	return s, query, frag
}

func parseSpecial(scheme, rest string) (string, bool) {
	rest = strings.TrimLeft(rest, `/\`)
	end := strings.IndexAny(rest, `/\?#`)
	if end < 0 {
		end = len(rest)
	}
	authority, after := rest[:end], rest[end:]

	var userinfo string
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		user, pass, hasPass := strings.Cut(authority[:at], ":")
		userinfo = pctEncode(user, setUserinfo)
		if p := pctEncode(pass, setUserinfo); hasPass && p != "" {
			userinfo += ":" + p
		}
		if userinfo != "" {
			userinfo += "@"
		}
		authority = authority[at+1:]
	}

	hostPart, port := authority, ""
	inBracket := false
	for j := 0; j < len(authority); j++ {
		switch authority[j] {
		case '[':
			inBracket = true
		case ']':
			inBracket = false
		case ':':
			if !inBracket {
				hostPart, port = authority[:j], authority[j+1:]
				j = len(authority)
			}
		}
	}
	if hostPart == "" {
		return "", false
	}
	host, ok := parseHost(hostPart)
	if !ok {
		return "", false
	}
	if port != "" {
		for j := 0; j < len(port); j++ {
			if !isASCIIDigit(port[j]) {
				return "", false
			}
		}
		digits := strings.TrimLeft(port, "0")
		n, err := strconv.Atoi("0" + digits)
		if err != nil || len(digits) > 5 || n > 65535 {
			return "", false
		}
		if (scheme == "http" && n == 80) || (scheme == "https" && n == 443) {
			port = ""
		} else {
			port = strconv.Itoa(n)
		}
	}

	pathStr, query, frag := splitQF(after)
	out := scheme + "://" + userinfo + host
	if port != "" {
		out += ":" + port
	}
	out += serializePath(strings.Split(strings.ReplaceAll(pathStr, `\`, "/"), "/"))
	if query != nil {
		out += "?" + pctEncode(*query, setSpecialQ)
	}
	if frag != nil {
		out += "#" + pctEncode(*frag, setFragment)
	}
	return out, true
}

func isDot(seg string) bool {
	return seg == "." || strings.EqualFold(seg, "%2e")
}

func isDotDot(seg string) bool {
	switch strings.ToLower(seg) {
	case "..", ".%2e", "%2e.", "%2e%2e":
		return true
	}
	return false
}

// serializePath takes the pieces of a path split on "/" (the first is the
// empty string before the leading slash, or the whole path when it has
// none) and resolves dot segments. Special URLs always have a path.
func serializePath(pieces []string) string {
	if len(pieces) > 0 && pieces[0] == "" {
		pieces = pieces[1:]
	}
	var segs []string
	for k, p := range pieces {
		last := k == len(pieces)-1
		switch {
		case isDotDot(p):
			if len(segs) > 0 {
				segs = segs[:len(segs)-1]
			}
			if last {
				segs = append(segs, "")
			}
		case isDot(p):
			if last {
				segs = append(segs, "")
			}
		default:
			segs = append(segs, pctEncode(p, setPath))
		}
	}
	if len(segs) == 0 {
		return "/"
	}
	return "/" + strings.Join(segs, "/")
}

var idnaProfile = idna.New(
	idna.MapForLookup(),
	idna.BidiRule(),
	idna.CheckJoiners(true),
	idna.CheckHyphens(false),
	idna.StrictDomainName(false),
	idna.Transitional(false),
	idna.VerifyDNSLength(false),
)

func pctDecode(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
			v, _ := strconv.ParseUint(s[i+1:i+3], 16, 8)
			b.WriteByte(byte(v))
			i += 2
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isHex(c byte) bool {
	return isASCIIDigit(c) || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

// parseHost is the host parser for special URLs.
func parseHost(h string) (string, bool) {
	if strings.HasPrefix(h, "[") {
		if !strings.HasSuffix(h, "]") {
			return "", false
		}
		a, ok := parseIPv6(h[1 : len(h)-1])
		if !ok {
			return "", false
		}
		return "[" + a + "]", true
	}
	d := pctDecode(h)
	var ascii string
	needIDNA := false
	for i := 0; i < len(d); i++ {
		if d[i] >= 0x80 {
			needIDNA = true
			break
		}
	}
	if needIDNA || strings.Contains(strings.ToLower(d), "xn--") {
		a, err := idnaProfile.ToASCII(d)
		if err != nil || a == "" {
			return "", false
		}
		ascii = a
	} else {
		ascii = strings.ToLower(d)
	}
	for i := 0; i < len(ascii); i++ {
		c := ascii[i]
		if c <= 0x20 || c == 0x7F || strings.IndexByte("#%/:<>?@[\\]^|", c) >= 0 {
			return "", false
		}
	}
	if endsInNumber(ascii) {
		return parseIPv4(ascii)
	}
	return ascii, true
}

func endsInNumber(h string) bool {
	parts := strings.Split(h, ".")
	if parts[len(parts)-1] == "" {
		if len(parts) == 1 {
			return false
		}
		parts = parts[:len(parts)-1]
	}
	last := parts[len(parts)-1]
	if last != "" {
		all := true
		for i := 0; i < len(last); i++ {
			if !isASCIIDigit(last[i]) {
				all = false
				break
			}
		}
		if all {
			return true
		}
	}
	_, ok := ipv4Number(last)
	return ok
}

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
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := base == 16 && isHex(c) || base == 10 && isASCIIDigit(c) || base == 8 && '0' <= c && c <= '7'
		if !ok {
			return 0, false
		}
	}
	n, err := strconv.ParseUint(s, base, 64)
	if err != nil {
		return 1 << 40, true // too large either way
	}
	return n, true
}

func parseIPv4(h string) (string, bool) {
	parts := strings.Split(h, ".")
	if parts[len(parts)-1] == "" && len(parts) > 1 {
		parts = parts[:len(parts)-1]
	}
	if len(parts) > 4 {
		return "", false
	}
	nums := make([]uint64, len(parts))
	for i, p := range parts {
		n, ok := ipv4Number(p)
		if !ok {
			return "", false
		}
		nums[i] = n
	}
	for _, n := range nums[:len(nums)-1] {
		if n > 255 {
			return "", false
		}
	}
	lastN := nums[len(nums)-1]
	if lastN >= 1<<(8*(5-len(nums))) {
		return "", false
	}
	v := lastN
	for i, n := range nums[:len(nums)-1] {
		v += n << (8 * (3 - i))
	}
	return strconv.FormatUint(v>>24, 10) + "." + strconv.FormatUint(v>>16&255, 10) + "." +
		strconv.FormatUint(v>>8&255, 10) + "." + strconv.FormatUint(v&255, 10), true
}

// parseIPv6 parses the inside of [...] and serializes it the WHATWG way:
// lowercase hex, the first longest run of two or more zero pieces
// compressed, never a dotted IPv4 tail.
func parseIPv6(s string) (string, bool) {
	var a [8]uint16
	piece, compress := 0, -1
	i := 0
	if strings.HasPrefix(s, ":") {
		if !strings.HasPrefix(s, "::") {
			return "", false
		}
		i += 2
		piece++
		compress = piece
	}
	for i < len(s) {
		if piece == 8 {
			return "", false
		}
		if s[i] == ':' {
			if compress != -1 {
				return "", false
			}
			i++
			piece++
			compress = piece
			continue
		}
		val, length := 0, 0
		for length < 4 && i < len(s) && isHex(s[i]) {
			d, _ := strconv.ParseUint(s[i:i+1], 16, 8)
			val = val*16 + int(d)
			i++
			length++
		}
		if i < len(s) && s[i] == '.' {
			if length == 0 {
				return "", false
			}
			i -= length
			if piece > 6 {
				return "", false
			}
			seen := 0
			for i < len(s) {
				v4 := -1
				if seen > 0 {
					if s[i] == '.' && seen < 4 {
						i++
					} else {
						return "", false
					}
				}
				if i >= len(s) || !isASCIIDigit(s[i]) {
					return "", false
				}
				for i < len(s) && isASCIIDigit(s[i]) {
					n := int(s[i] - '0')
					switch {
					case v4 == -1:
						v4 = n
					case v4 == 0:
						return "", false
					default:
						v4 = v4*10 + n
					}
					if v4 > 255 {
						return "", false
					}
					i++
				}
				a[piece] = a[piece]*0x100 + uint16(v4)
				seen++
				if seen == 2 || seen == 4 {
					piece++
				}
			}
			if seen != 4 {
				return "", false
			}
			break
		} else if i < len(s) && s[i] == ':' {
			i++
			if i >= len(s) {
				return "", false
			}
		} else if i < len(s) {
			return "", false
		}
		a[piece] = uint16(val)
		piece++
	}
	if compress != -1 {
		swaps := piece - compress
		piece = 7
		for piece != 0 && swaps > 0 {
			a[piece], a[compress+swaps-1] = a[compress+swaps-1], a[piece]
			piece--
			swaps--
		}
	} else if piece != 8 {
		return "", false
	}

	// The first longest run of zero pieces, if longer than one.
	best, bestLen := -1, 1
	for j := 0; j < 8; {
		if a[j] != 0 {
			j++
			continue
		}
		k := j
		for k < 8 && a[k] == 0 {
			k++
		}
		if k-j > bestLen {
			best, bestLen = j, k-j
		}
		j = k
	}
	var b strings.Builder
	ignore0 := false
	for j := 0; j < 8; j++ {
		if ignore0 && a[j] == 0 {
			continue
		}
		ignore0 = false
		if j == best {
			if j == 0 {
				b.WriteString("::")
			} else {
				b.WriteString(":")
			}
			ignore0 = true
			continue
		}
		b.WriteString(strconv.FormatUint(uint64(a[j]), 16))
		if j != 7 {
			b.WriteByte(':')
		}
	}
	return b.String(), true
}

// parseNonSpecial handles mailto: and other non-special schemes: an
// opaque path, or an authority after "//".
func parseNonSpecial(scheme, rest string) (string, bool) {
	if !strings.HasPrefix(rest, "//") {
		p, query, frag := splitQF(rest)
		out := scheme + ":" + pctEncode(p, setC0)
		if query != nil {
			out += "?" + pctEncode(*query, setQuery)
		}
		if frag != nil {
			out += "#" + pctEncode(*frag, setFragment)
		}
		return out, true
	}
	rest = rest[2:]
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	authority, after := rest[:end], rest[end:]
	var userinfo string
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		user, pass, hasPass := strings.Cut(authority[:at], ":")
		userinfo = pctEncode(user, setUserinfo)
		if p := pctEncode(pass, setUserinfo); hasPass && p != "" {
			userinfo += ":" + p
		}
		if userinfo != "" {
			userinfo += "@"
		}
		authority = authority[at+1:]
	}
	host, port := authority, ""
	if j := strings.LastIndexByte(authority, ':'); j >= 0 && !strings.Contains(authority[j:], "]") {
		host, port = authority[:j], authority[j+1:]
		for k := 0; k < len(port); k++ {
			if !isASCIIDigit(port[k]) {
				return "", false
			}
		}
		if port != "" {
			digits := strings.TrimLeft(port, "0")
			n, err := strconv.Atoi("0" + digits)
			if err != nil || len(digits) > 5 || n > 65535 {
				return "", false
			}
			port = strconv.Itoa(n)
		}
	}
	if strings.HasPrefix(host, "[") {
		if !strings.HasSuffix(host, "]") {
			return "", false
		}
		a, ok := parseIPv6(host[1 : len(host)-1])
		if !ok {
			return "", false
		}
		host = "[" + a + "]"
	} else {
		for k := 0; k < len(host); k++ {
			c := host[k]
			if c == 0 || strings.IndexByte(" #/:<>?@[\\]^|", c) >= 0 {
				return "", false
			}
		}
		host = pctEncode(host, setC0)
	}
	if host == "" && (userinfo != "" || port != "") {
		return "", false
	}
	p, query, frag := splitQF(after)
	out := scheme + "://" + userinfo + host
	if port != "" {
		out += ":" + port
	}
	if p != "" {
		segs := strings.Split(p, "/")[1:]
		var kept []string
		for k, sgm := range segs {
			last := k == len(segs)-1
			switch {
			case isDotDot(sgm):
				if len(kept) > 0 {
					kept = kept[:len(kept)-1]
				}
				if last {
					kept = append(kept, "")
				}
			case isDot(sgm):
				if last {
					kept = append(kept, "")
				}
			default:
				kept = append(kept, pctEncode(sgm, setPath))
			}
		}
		out += "/" + strings.Join(kept, "/")
	}
	if query != nil {
		out += "?" + pctEncode(*query, setQuery)
	}
	if frag != nil {
		out += "#" + pctEncode(*frag, setFragment)
	}
	return out, true
}
