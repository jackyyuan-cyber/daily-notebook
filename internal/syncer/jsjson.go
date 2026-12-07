package syncer

// JSON as JavaScript reads and writes it. The remote objects are what the
// TypeScript engine wrote with JSON.stringify, and other devices (older
// builds, the iOS app) compare and re-send them, so this package encodes
// rows exactly as JSON.stringify did: objects keep their insertion order
// (array-index keys first, ascending), strings escape only what
// JSON.stringify escapes (not <, >, & or U+2028), numbers are JavaScript
// doubles printed the way Number.prototype.toString prints them, and -0,
// NaN and Infinity print as JSON.stringify prints them.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Obj is a JSON object with its keys in insertion order, as a JavaScript
// object keeps them. Values are nil, bool, float64, int64, string, []byte
// (written as base64), []any or *Obj.
type Obj struct {
	keys []string
	vals map[string]any
}

// NewObj is an empty object.
func NewObj() *Obj { return &Obj{vals: map[string]any{}} }

// Set sets a key; a new key goes last, an existing one keeps its place.
func (o *Obj) Set(k string, v any) {
	if _, ok := o.vals[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.vals[k] = v
}

// Get is a key's value; ok is false when the key is absent (undefined).
func (o *Obj) Get(k string) (v any, ok bool) {
	v, ok = o.vals[k]
	return v, ok
}

// Has reports whether the key is present.
func (o *Obj) Has(k string) bool { _, ok := o.vals[k]; return ok }

// Keys are the keys in insertion order.
func (o *Obj) Keys() []string { return o.keys }

// Len is the number of keys.
func (o *Obj) Len() int { return len(o.keys) }

// MarshalJSON writes the object as JSON.stringify does.
func (o *Obj) MarshalJSON() ([]byte, error) { return appendJS(nil, o), nil }

// Stringify is JSON.stringify(v).
func Stringify(v any) string { return string(appendJS(nil, v)) }

// arrayIndex reports whether k is a canonical array index ("0", "17"; not
// "01" or "4294967295"), which JavaScript orders before other keys.
func arrayIndex(k string) (uint64, bool) {
	if k == "" || len(k) > 10 || (len(k) > 1 && k[0] == '0') {
		return 0, false
	}
	n, err := strconv.ParseUint(k, 10, 64)
	if err != nil || n >= math.MaxUint32 {
		return 0, false
	}
	return n, true
}

// ordered is the key order of OwnPropertyKeys: array indices ascending,
// then the rest in insertion order.
func (o *Obj) ordered() []string {
	var idx []string
	for _, k := range o.keys {
		if _, ok := arrayIndex(k); ok {
			idx = append(idx, k)
		}
	}
	if len(idx) == 0 {
		return o.keys
	}
	for i := 1; i < len(idx); i++ { // insertion sort: few keys
		for j := i; j > 0; j-- {
			a, _ := arrayIndex(idx[j-1])
			b, _ := arrayIndex(idx[j])
			if a <= b {
				break
			}
			idx[j-1], idx[j] = idx[j], idx[j-1]
		}
	}
	out := idx
	for _, k := range o.keys {
		if _, ok := arrayIndex(k); !ok {
			out = append(out, k)
		}
	}
	return out
}

func appendJS(b []byte, v any) []byte {
	switch x := v.(type) {
	case nil:
		return append(b, "null"...)
	case bool:
		if x {
			return append(b, "true"...)
		}
		return append(b, "false"...)
	case float64:
		return appendNumber(b, x)
	case int64:
		if x > -1<<53 && x < 1<<53 {
			return strconv.AppendInt(b, x, 10)
		}
		return appendNumber(b, float64(x))
	case int:
		return appendJS(b, int64(x))
	case string:
		return appendString(b, x)
	case []byte:
		return appendString(b, base64.StdEncoding.EncodeToString(x))
	case json.RawMessage:
		return append(b, x...)
	case []any:
		b = append(b, '[')
		for i, e := range x {
			if i > 0 {
				b = append(b, ',')
			}
			b = appendJS(b, e)
		}
		return append(b, ']')
	case *Obj:
		b = append(b, '{')
		for i, k := range x.ordered() {
			if i > 0 {
				b = append(b, ',')
			}
			b = appendString(b, k)
			b = append(b, ':')
			b = appendJS(b, x.vals[k])
		}
		return append(b, '}')
	}
	panic(fmt.Sprintf("syncer: cannot encode %T", v))
}

// appendNumber prints a double as JSON.stringify does: Number's toString,
// with "null" for NaN and the infinities and "0" for -0.
func appendNumber(b []byte, f float64) []byte {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return append(b, "null"...)
	}
	if f == 0 {
		return append(b, '0')
	}
	// Shortest round-trip digits; exponent form below 1e-6 and from 1e21,
	// as ECMAScript's Number::toString (and encoding/json) do.
	abs := math.Abs(f)
	if abs < 1e-6 || abs >= 1e21 {
		n := len(b)
		b = strconv.AppendFloat(b, f, 'e', -1, 64)
		// "1e-07" → "1e-7"
		if m := len(b); m-n >= 4 && b[m-4] == 'e' && b[m-3] == '-' && b[m-2] == '0' {
			b[m-2] = b[m-1]
			b = b[:m-1]
		}
		return b
	}
	return strconv.AppendFloat(b, f, 'f', -1, 64)
}

const hexDigits = "0123456789abcdef"

// appendString quotes s as JSON.stringify does: ", \ and control
// characters escaped, everything else as is.
func appendString(b []byte, s string) []byte {
	b = append(b, '"')
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			switch c {
			case '"':
				b = append(b, '\\', '"')
			case '\\':
				b = append(b, '\\', '\\')
			case '\b':
				b = append(b, '\\', 'b')
			case '\f':
				b = append(b, '\\', 'f')
			case '\n':
				b = append(b, '\\', 'n')
			case '\r':
				b = append(b, '\\', 'r')
			case '\t':
				b = append(b, '\\', 't')
			default:
				if c < 0x20 {
					b = append(b, '\\', 'u', '0', '0', hexDigits[c>>4], hexDigits[c&0xf])
				} else {
					b = append(b, c)
				}
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			b = utf8.AppendRune(b, utf8.RuneError)
		} else {
			b = append(b, s[i:i+size]...)
		}
		i += size
	}
	return append(b, '"')
}

// Parse is JSON.parse: objects as *Obj (a repeated key keeps its first
// place and takes the last value), numbers as float64.
func Parse(text string) (any, error) {
	d := json.NewDecoder(strings.NewReader(text))
	d.UseNumber()
	v, err := parseValue(d)
	if err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errors.New("syncer: unexpected data after JSON value")
	}
	return v, nil
}

// ParseObj is Parse for text that must hold an object.
func ParseObj(text string) (*Obj, error) {
	v, err := Parse(text)
	if err != nil {
		return nil, err
	}
	o, ok := v.(*Obj)
	if !ok {
		return nil, fmt.Errorf("syncer: expected a JSON object, got %s", Stringify(v))
	}
	return o, nil
}

func parseValue(d *json.Decoder) (any, error) {
	t, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch x := t.(type) {
	case json.Delim:
		switch x {
		case '{':
			o := NewObj()
			for d.More() {
				kt, err := d.Token()
				if err != nil {
					return nil, err
				}
				k, _ := kt.(string)
				v, err := parseValue(d)
				if err != nil {
					return nil, err
				}
				o.Set(k, v)
			}
			if _, err := d.Token(); err != nil {
				return nil, err
			}
			return o, nil
		case '[':
			arr := []any{}
			for d.More() {
				v, err := parseValue(d)
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
			if _, err := d.Token(); err != nil {
				return nil, err
			}
			return arr, nil
		}
		return nil, fmt.Errorf("syncer: unexpected %v", x)
	case json.Number:
		f, err := strconv.ParseFloat(string(x), 64)
		if err != nil && !errors.Is(err, strconv.ErrRange) {
			return nil, err
		}
		return f, nil // out of range: ±Inf (or 0), as JSON.parse
	default:
		return t, nil // nil, bool, string
	}
}

// ---------- JavaScript semantics the engine relies on ----------

// truthy is JavaScript's Boolean(v).
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0 && !math.IsNaN(x)
	case int64:
		return x != 0
	case string:
		return x != ""
	}
	return true
}

// toNumber is JavaScript's Number(v) for the values rows hold.
func toNumber(v any) float64 {
	switch x := v.(type) {
	case nil:
		return 0
	case bool:
		if x {
			return 1
		}
		return 0
	case float64:
		return x
	case int64:
		return float64(x)
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return f
		}
		return math.NaN()
	}
	return math.NaN()
}

// jsString is String(v) for template literals.
func jsString(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return x
	case bool, float64, int64:
		return string(appendJS(nil, x))
	}
	return Stringify(v)
}

// lessUTF16 orders strings as Array.prototype.sort does by default: by
// UTF-16 code units.
func lessUTF16(a, b string) bool {
	ua, ub := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(ua) && i < len(ub); i++ {
		if ua[i] != ub[i] {
			return ua[i] < ub[i]
		}
	}
	return len(ua) < len(ub)
}

// fromBase64 is atob for the data column (padding optional).
func fromBase64(s string) ([]byte, error) {
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
}
