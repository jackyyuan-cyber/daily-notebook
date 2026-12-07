package mcptools

// JSON as JavaScript writes it: the documents (Tiptap JSON, with keys in
// the order ProseMirror writes them) and the tools' results
// (JSON.stringify(result, null, 2)), so what agents read is byte for byte
// what the TypeScript server sent.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// jnode is a Tiptap JSON node. Content nil means the key is absent; an
// empty non-nil slice is "content": [].
type jnode struct {
	Type    string
	Attrs   attrList // nil: no "attrs" key
	Content []*jnode
	Marks   []jmark
	Text    *string
	// HasMarks: a "marks" key was present (even empty or undefined in JS).
}

type jmark struct {
	Type  string
	Attrs attrList
}

type attrKV struct {
	Key string
	Val json.RawMessage
}

type attrList []attrKV

func (a attrList) get(k string) (json.RawMessage, bool) {
	for _, kv := range a {
		if kv.Key == k {
			return kv.Val, true
		}
	}
	return nil, false
}

// str is the attribute as a string; "" when absent, null or not a string.
func (a attrList) str(k string) string {
	v, ok := a.get(k)
	if !ok {
		return ""
	}
	var s string
	if json.Unmarshal(v, &s) != nil {
		return ""
	}
	return s
}

// strOrNil distinguishes a missing or null attribute.
func (a attrList) strOrNil(k string) (string, bool) {
	v, ok := a.get(k)
	if !ok || string(v) == "null" {
		return "", false
	}
	var s string
	if json.Unmarshal(v, &s) != nil {
		return string(v), true
	}
	return s, true
}

// truthy is JavaScript truthiness of the attribute.
func (a attrList) truthy(k string) bool {
	v, ok := a.get(k)
	if !ok {
		return false
	}
	return rawTruthy(v)
}

func rawTruthy(v json.RawMessage) bool {
	s := string(v)
	switch s {
	case "null", "false", "0", `""`, "-0":
		return false
	}
	if s != "" && (s[0] == '-' || (s[0] >= '0' && s[0] <= '9')) {
		f, err := strconv.ParseFloat(s, 64)
		return err == nil && f != 0 && !math.IsNaN(f)
	}
	return true
}

func (a attrList) set(k string, v json.RawMessage) attrList {
	for i, kv := range a {
		if kv.Key == k {
			out := append(attrList(nil), a...)
			out[i].Val = v
			return out
		}
	}
	return append(append(attrList(nil), a...), attrKV{k, v})
}

func rawStr(s string) json.RawMessage { return json.RawMessage(jsQuote(s)) }

func rawNum(f float64) json.RawMessage { return json.RawMessage(jsNumber(f)) }

var rawNull = json.RawMessage("null")

func textNode(s string) *jnode { return &jnode{Type: "text", Text: &s} }

func (n *jnode) text() string {
	if n.Text == nil {
		return ""
	}
	return *n.Text
}

func (n *jnode) copy() *jnode { c := *n; return &c }

// ---------- Reading stored documents ----------

func decodeNode(raw json.RawMessage) (*jnode, error) {
	kvs, err := decodeObject(raw)
	if err != nil {
		return nil, err
	}
	n := &jnode{}
	for _, kv := range kvs {
		switch kv.Key {
		case "type":
			var s string
			if json.Unmarshal(kv.Val, &s) == nil {
				n.Type = s
			}
		case "attrs":
			if string(kv.Val) == "null" {
				continue
			}
			a, err := decodeObject(kv.Val)
			if err != nil {
				return nil, err
			}
			n.Attrs = attrList(a)
			if n.Attrs == nil {
				n.Attrs = attrList{}
			}
		case "content":
			if string(kv.Val) == "null" {
				continue
			}
			var items []json.RawMessage
			if err := json.Unmarshal(kv.Val, &items); err != nil {
				return nil, err
			}
			n.Content = make([]*jnode, 0, len(items))
			for _, it := range items {
				c, err := decodeNode(it)
				if err != nil {
					return nil, err
				}
				n.Content = append(n.Content, c)
			}
		case "marks":
			var items []json.RawMessage
			if err := json.Unmarshal(kv.Val, &items); err != nil {
				continue
			}
			n.Marks = []jmark{}
			for _, it := range items {
				mk, err := decodeObject(it)
				if err != nil {
					return nil, err
				}
				var m jmark
				for _, x := range mk {
					switch x.Key {
					case "type":
						_ = json.Unmarshal(x.Val, &m.Type)
					case "attrs":
						if string(x.Val) != "null" {
							a, _ := decodeObject(x.Val)
							m.Attrs = attrList(a)
							if m.Attrs == nil {
								m.Attrs = attrList{}
							}
						}
					}
				}
				n.Marks = append(n.Marks, m)
			}
		case "text":
			var s string
			if json.Unmarshal(kv.Val, &s) == nil {
				n.Text = &s
			}
		}
	}
	return n, nil
}

// decodeObject reads a JSON object keeping its key order (values compacted).
func decodeObject(raw json.RawMessage) ([]attrKV, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := t.(json.Delim); !ok || d != '{' {
		return nil, fmt.Errorf("not an object")
	}
	var out []attrKV
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		k, _ := kt.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		var b bytes.Buffer
		if json.Compact(&b, v) == nil {
			v = b.Bytes()
		}
		// Later keys win, as in JSON.parse, at the first key's place.
		replaced := false
		for i := range out {
			if out[i].Key == k {
				out[i].Val = v
				replaced = true
			}
		}
		if !replaced {
			out = append(out, attrKV{k, v})
		}
	}
	return out, nil
}

// ---------- Writing documents (JSON.stringify, compact) ----------

func (n *jnode) writeJSON(b *strings.Builder) {
	b.WriteString(`{"type":`)
	b.WriteString(jsQuote(n.Type))
	if n.Attrs != nil {
		b.WriteString(`,"attrs":`)
		writeAttrs(b, n.Attrs)
	}
	if n.Content != nil {
		b.WriteString(`,"content":[`)
		for i, c := range n.Content {
			if i > 0 {
				b.WriteByte(',')
			}
			c.writeJSON(b)
		}
		b.WriteByte(']')
	}
	if n.Marks != nil {
		b.WriteString(`,"marks":[`)
		for i, m := range n.Marks {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(`{"type":`)
			b.WriteString(jsQuote(m.Type))
			if m.Attrs != nil {
				b.WriteString(`,"attrs":`)
				writeAttrs(b, m.Attrs)
			}
			b.WriteByte('}')
		}
		b.WriteByte(']')
	}
	if n.Text != nil {
		b.WriteString(`,"text":`)
		b.WriteString(jsQuote(*n.Text))
	}
	b.WriteByte('}')
}

func writeAttrs(b *strings.Builder, a attrList) {
	b.WriteByte('{')
	for i, kv := range a {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(jsQuote(kv.Key))
		b.WriteByte(':')
		b.Write(kv.Val)
	}
	b.WriteByte('}')
}

func (n *jnode) jsonString() string {
	var b strings.Builder
	n.writeJSON(&b)
	return b.String()
}

// jsQuote is JSON.stringify of a string.
func jsQuote(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for i := 0; i < len(s); {
		r, w := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20:
			fmt.Fprintf(&b, `\u%04x`, r)
		case r == utf8.RuneError && w == 1:
			b.WriteString(`�`)
		default:
			b.WriteString(s[i : i+w])
		}
		i += w
	}
	b.WriteByte('"')
	return b.String()
}

// jsNumber formats a number as JavaScript's String(n) does.
func jsNumber(f float64) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "null"
	}
	if f == 0 {
		return "0"
	}
	abs := math.Abs(f)
	if abs >= 1e21 || abs < 1e-6 {
		s := strconv.FormatFloat(f, 'e', -1, 64)
		// Go writes 1e-07; JavaScript 1e-7.
		if i := strings.Index(s, "e"); i >= 0 {
			mant, exp := s[:i], s[i+1:]
			sign := exp[0]
			exp = strings.TrimLeft(exp[1:], "0")
			if exp == "" {
				exp = "0"
			}
			s = mant + "e" + string(sign) + exp
		}
		return s
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// ---------- Tool results: JSON.stringify(value, null, 2) ----------

// obj is a JavaScript object literal: keys in order. A value of type
// undefinedT (or a nil omittable) leaves its key out, as JSON.stringify does.
type obj []kv

type kv struct {
	K string
	V any
}

type undefinedT struct{}

// undef is JavaScript's undefined: the key is left out.
var undef = undefinedT{}

func (o obj) with(k string, v any) obj {
	for i := range o {
		if o[i].K == k {
			out := append(obj(nil), o...)
			out[i].V = v
			return out
		}
	}
	return append(append(obj(nil), o...), kv{k, v})
}

func (o obj) get(k string) any {
	for _, x := range o {
		if x.K == k {
			return x.V
		}
	}
	return undef
}

// stringify2 is JSON.stringify(v, null, 2).
func stringify2(v any) string {
	var b strings.Builder
	writeJS(&b, v, "", "  ")
	return b.String()
}

// stringify is JSON.stringify(v).
func stringify(v any) string {
	var b strings.Builder
	writeJS(&b, v, "", "")
	return b.String()
}

func writeJS(b *strings.Builder, v any, ind, gap string) {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case undefinedT:
		b.WriteString("null")
	case bool:
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case string:
		b.WriteString(jsQuote(x))
	case *string:
		if x == nil {
			b.WriteString("null")
		} else {
			b.WriteString(jsQuote(*x))
		}
	case int:
		b.WriteString(strconv.Itoa(x))
	case int64:
		b.WriteString(strconv.FormatInt(x, 10))
	case *int64:
		if x == nil {
			b.WriteString("null")
		} else {
			b.WriteString(strconv.FormatInt(*x, 10))
		}
	case float64:
		b.WriteString(jsNumber(x))
	case json.RawMessage:
		var anyv any
		dec := json.NewDecoder(bytes.NewReader(x))
		dec.UseNumber()
		if dec.Decode(&anyv) != nil {
			b.WriteString("null")
			return
		}
		writeJS(b, fromDecoded(x, anyv), ind, gap)
	case json.Number:
		f, _ := x.Float64()
		b.WriteString(jsNumber(f))
	case obj:
		var keys []kv
		for _, e := range x {
			if _, u := e.V.(undefinedT); u {
				continue
			}
			keys = append(keys, e)
		}
		if len(keys) == 0 {
			b.WriteString("{}")
			return
		}
		inner := ind + gap
		b.WriteString("{")
		for i, e := range keys {
			if gap != "" {
				b.WriteString("\n" + inner)
			}
			b.WriteString(jsQuote(e.K))
			b.WriteString(":")
			if gap != "" {
				b.WriteString(" ")
			}
			writeJS(b, e.V, inner, gap)
			if i < len(keys)-1 {
				b.WriteByte(',')
			}
		}
		if gap != "" {
			b.WriteString("\n" + ind)
		}
		b.WriteByte('}')
	case []any:
		if len(x) == 0 {
			b.WriteString("[]")
			return
		}
		inner := ind + gap
		b.WriteString("[")
		for i, e := range x {
			if gap != "" {
				b.WriteString("\n" + inner)
			}
			if _, u := e.(undefinedT); u {
				b.WriteString("null")
			} else {
				writeJS(b, e, inner, gap)
			}
			if i < len(x)-1 {
				b.WriteByte(',')
			}
		}
		if gap != "" {
			b.WriteString("\n" + ind)
		}
		b.WriteByte(']')
	case map[string]any:
		// Only for decoded JSON objects without an order to keep.
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		o := obj{}
		for _, k := range keys {
			o = append(o, kv{k, x[k]})
		}
		writeJS(b, o, ind, gap)
	default:
		rv := reflect.ValueOf(v)
		if rv.Kind() == reflect.Slice {
			arr := make([]any, rv.Len())
			for i := range arr {
				arr[i] = rv.Index(i).Interface()
			}
			writeJS(b, arr, ind, gap)
			return
		}
		raw, _ := json.Marshal(v)
		writeJS(b, json.RawMessage(raw), ind, gap)
	}
}

// fromDecoded turns decoded JSON into ordered values (objects keep their key order).
func fromDecoded(raw json.RawMessage, v any) any {
	switch x := v.(type) {
	case map[string]any:
		kvs, err := decodeObject(raw)
		if err != nil {
			return x
		}
		o := obj{}
		for _, e := range kvs {
			var sub any
			dec := json.NewDecoder(bytes.NewReader(e.Val))
			dec.UseNumber()
			_ = dec.Decode(&sub)
			o = append(o, kv{e.Key, fromDecoded(e.Val, sub)})
		}
		return o
	case []any:
		var raws []json.RawMessage
		_ = json.Unmarshal(raw, &raws)
		out := make([]any, len(x))
		for i := range x {
			if i < len(raws) {
				out[i] = fromDecoded(raws[i], x[i])
			} else {
				out[i] = x[i]
			}
		}
		return out
	}
	return v
}
