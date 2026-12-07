package mcptools

// The note editor's ProseMirror schema (content.ts contentExtensions), and
// what schema.nodeFromJSON(json).check() and node.toJSON() do with a
// document: unknown attributes dropped, defaults filled in, adjacent text
// with the same marks joined, marks in rank order, and the same errors for
// content the schema cannot hold.

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

type nodeSpec struct {
	attrs         attrList // defaults, in order
	content       string   // content expression
	groups        []string
	inline        bool
	textblock     bool
	leaf          bool
	noMarks       bool // marks: "" (code blocks)
	inlineContent bool
}

type markSpec struct {
	attrs    attrList
	rank     int
	excludes string // "" only itself; "_" everything
}

func raw(s string) json.RawMessage { return json.RawMessage(s) }

var schemaNodes = map[string]*nodeSpec{
	"paragraph":      {content: "inline*", groups: []string{"block"}, textblock: true, inlineContent: true},
	"blockquote":     {content: "block+", groups: []string{"block"}},
	"bulletList":     {content: "listItem+", groups: []string{"block", "list"}},
	"doc":            {content: "block+"},
	"hardBreak":      {groups: []string{"inline"}, inline: true, leaf: true},
	"heading":        {attrs: attrList{{"level", raw("1")}}, content: "inline*", groups: []string{"block"}, textblock: true, inlineContent: true},
	"horizontalRule": {groups: []string{"block"}, leaf: true},
	"listItem":       {content: "paragraph block*"},
	"orderedList":    {attrs: attrList{{"start", raw("1")}, {"type", raw("null")}}, content: "listItem+", groups: []string{"block", "list"}},
	"text":           {groups: []string{"inline"}, inline: true, leaf: true},
	"codeBlock":      {attrs: attrList{{"language", raw("null")}}, content: "text*", groups: []string{"block"}, textblock: true, noMarks: true, inlineContent: true},
	"taskList":       {content: "taskItem+", groups: []string{"block", "list"}},
	"taskItem":       {attrs: attrList{{"checked", raw("false")}}, content: "paragraph block*"},
	"table":          {content: "tableRow+", groups: []string{"block"}},
	"tableRow":       {content: "(tableCell | tableHeader)*"},
	"tableHeader":    {attrs: attrList{{"colspan", raw("1")}, {"rowspan", raw("1")}, {"colwidth", raw("null")}, {"align", raw("null")}}, content: "block+"},
	"tableCell":      {attrs: attrList{{"colspan", raw("1")}, {"rowspan", raw("1")}, {"colwidth", raw("null")}, {"align", raw("null")}}, content: "block+"},
	"image":          {attrs: attrList{{"attachment", raw("null")}, {"src", raw("null")}, {"alt", raw(`""`)}, {"width", raw("0")}, {"height", raw("0")}, {"widthPct", raw("null")}}, groups: []string{"block"}, leaf: true},
	"video": {attrs: attrList{{"media", raw("null")}, {"file", raw("null")}, {"src", raw("null")}, {"embed", raw("null")}, {"embedId", raw("null")}, {"name", raw(`""`)},
		{"width", raw("0")}, {"height", raw("0")}, {"widthPct", raw("null")}, {"uploadKey", raw("null")}}, groups: []string{"block"}, leaf: true},
	"htmlBlock": {attrs: attrList{{"code", raw(`""`)}, {"editing", raw("false")}, {"collapsed", raw("false")}}, groups: []string{"block"}, leaf: true},
	"sheet": {attrs: attrList{{"media", raw("null")}, {"file", raw("null")}, {"name", raw(`""`)}, {"size", raw("0")}, {"data", raw(`{"sheets":[]}`)},
		{"active", raw("0")}, {"uploadKey", raw("null")}}, groups: []string{"block"}, leaf: true},
	"pdf": {attrs: attrList{{"media", raw("null")}, {"file", raw("null")}, {"name", raw(`""`)}, {"size", raw("0")}, {"mime", raw(`""`)}, {"uploadKey", raw("null")},
		{"pages", raw("null")}, {"text", raw(`""`)}, {"collapsed", raw("false")}}, groups: []string{"block"}, leaf: true},
	"attachment": {attrs: attrList{{"media", raw("null")}, {"file", raw("null")}, {"name", raw(`""`)}, {"size", raw("0")}, {"mime", raw(`""`)}, {"uploadKey", raw("null")}},
		groups: []string{"block"}, leaf: true},
	"linkCard": {attrs: attrList{{"href", raw(`""`)}, {"view", raw(`"card"`)}, {"title", raw(`""`)}, {"description", raw(`""`)}, {"site", raw(`""`)}, {"image", raw(`""`)},
		{"imageAttachment", raw("null")}, {"icon", raw(`""`)}, {"embeddable", raw("true")}, {"height", raw("480")}}, groups: []string{"block"}, leaf: true},
}

var schemaMarks = map[string]*markSpec{
	"link":      {attrs: attrList{{"href", raw("null")}, {"target", raw(`"_blank"`)}, {"rel", raw(`"noopener noreferrer nofollow"`)}, {"class", raw("null")}, {"title", raw("null")}}, rank: 0},
	"bold":      {rank: 1},
	"code":      {rank: 2, excludes: "_"},
	"italic":    {rank: 3},
	"strike":    {rank: 4},
	"underline": {rank: 5},
	"highlight": {rank: 6},
}

func inGroup(typ, group string) bool {
	s, ok := schemaNodes[typ]
	if !ok {
		return false
	}
	if typ == group {
		return true
	}
	for _, g := range s.groups {
		if g == group {
			return true
		}
	}
	return false
}

// firstMatches: whether parent's content may start with a node of type child.
func firstMatches(parent, child string) bool {
	s, ok := schemaNodes[parent]
	if !ok {
		return false
	}
	switch s.content {
	case "block+":
		return inGroup(child, "block")
	case "inline*":
		return inGroup(child, "inline")
	case "text*":
		return child == "text"
	case "paragraph block*":
		return child == "paragraph"
	case "listItem+":
		return child == "listItem"
	case "taskItem+":
		return child == "taskItem"
	case "tableRow+":
		return child == "tableRow"
	case "(tableCell | tableHeader)*":
		return child == "tableCell" || child == "tableHeader"
	}
	return false
}

func validContent(parent string, kids []*jnode) bool {
	s := schemaNodes[parent]
	all := func(group string, min int) bool {
		if len(kids) < min {
			return false
		}
		for _, k := range kids {
			if !inGroup(k.Type, group) {
				return false
			}
		}
		return true
	}
	ok := false
	switch s.content {
	case "":
		ok = len(kids) == 0
	case "block+":
		ok = all("block", 1)
	case "inline*":
		ok = all("inline", 0)
	case "text*":
		ok = all("text", 0)
	case "paragraph block*":
		ok = len(kids) > 0 && kids[0].Type == "paragraph" && all("block", 1)
	case "listItem+":
		ok = all("listItem", 1)
	case "taskItem+":
		ok = all("taskItem", 1)
	case "tableRow+":
		ok = all("tableRow", 1)
	case "(tableCell | tableHeader)*":
		ok = true
		for _, k := range kids {
			if k.Type != "tableCell" && k.Type != "tableHeader" {
				ok = false
			}
		}
	}
	if !ok {
		return false
	}
	// Marks the node lets its children carry.
	for _, k := range kids {
		if len(k.Marks) > 0 && (s.noMarks || !s.inlineContent) {
			return false
		}
	}
	return true
}

// pmError is a RangeError from ProseMirror, reported as its message.
type pmError struct{ msg string }

func (e *pmError) Error() string { return e.msg }

// normalizeDoc is schema.nodeFromJSON(json).check() then toJSON().
func normalizeDoc(n *jnode) (*jnode, error) {
	out, err := fromJSON(n)
	if err != nil {
		return nil, err
	}
	if err := check(out); err != nil {
		return nil, err
	}
	return out, nil
}

func fromJSON(n *jnode) (*jnode, error) {
	if n == nil {
		return nil, &pmError{"Invalid input for Node.fromJSON"}
	}
	spec, ok := schemaNodes[n.Type]
	if !ok {
		return nil, &pmError{"Unknown node type: " + n.Type}
	}
	var marks []jmark
	if n.Marks != nil {
		for _, m := range n.Marks {
			ms, ok := schemaMarks[m.Type]
			if !ok {
				return nil, &pmError{fmt.Sprintf("There is no mark type %s in this schema", m.Type)}
			}
			mm := jmark{Type: m.Type}
			if ms.attrs != nil {
				mm.Attrs = computeAttrs(ms.attrs, m.Attrs)
			}
			marks = append(marks, mm)
		}
		sort.SliceStable(marks, func(i, j int) bool { return schemaMarks[marks[i].Type].rank < schemaMarks[marks[j].Type].rank })
	}
	if n.Type == "text" {
		if n.Text == nil {
			return nil, &pmError{"Invalid text node in JSON"}
		}
		if *n.Text == "" {
			return nil, &pmError{"Empty text nodes are not allowed"}
		}
		t := *n.Text
		return &jnode{Type: "text", Text: &t, Marks: marks}, nil
	}
	out := &jnode{Type: n.Type, Marks: marks}
	if spec.attrs != nil {
		out.Attrs = computeAttrs(spec.attrs, n.Attrs)
	}
	if len(n.Content) > 0 {
		var kids []*jnode
		for _, c := range n.Content {
			k, err := fromJSON(c)
			if err != nil {
				return nil, err
			}
			// Fragment.fromArray joins adjacent text with the same markup.
			if l := len(kids); l > 0 && k.Type == "text" && kids[l-1].Type == "text" && sameMarks(kids[l-1].Marks, k.Marks) {
				s := kids[l-1].text() + k.text()
				j := kids[l-1].copy()
				j.Text = &s
				kids[l-1] = j
				continue
			}
			kids = append(kids, k)
		}
		out.Content = kids
	}
	return out, nil
}

func computeAttrs(defaults, given attrList) attrList {
	out := make(attrList, 0, len(defaults))
	for _, d := range defaults {
		v := d.Val
		if g, ok := given.get(d.Key); ok {
			v = g
		}
		out = append(out, attrKV{d.Key, v})
	}
	return out
}

func sameMarks(a, b []jmark) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Type != b[i].Type || !attrsEqual(a[i].Attrs, b[i].Attrs) {
			return false
		}
	}
	return true
}

func check(n *jnode) error {
	if !validContent(n.Type, n.Content) {
		s := fragmentString(n.Content)
		if len(s) > 50 {
			s = headChars(s, 50)
		}
		return &pmError{fmt.Sprintf("Invalid content for node %s: %s", n.Type, s)}
	}
	// Mark.addToSet over the marks must give the same set.
	if len(n.Marks) > 0 {
		var set []jmark
		for _, m := range n.Marks {
			set = addToSet(m, set)
		}
		if !sameMarks(set, n.Marks) {
			names := make([]string, len(n.Marks))
			for i, m := range n.Marks {
				names[i] = m.Type
			}
			return &pmError{fmt.Sprintf("Invalid collection of marks for node %s: %s", n.Type, strings.Join(names, ","))}
		}
	}
	for _, c := range n.Content {
		if err := check(c); err != nil {
			return err
		}
	}
	return nil
}

func excludes(a, b string) bool {
	if a == b {
		return true
	}
	return schemaMarks[a].excludes == "_"
}

func addToSet(m jmark, set []jmark) []jmark {
	var cp []jmark
	copied := false
	placed := false
	for i, other := range set {
		if other.Type == m.Type && attrsEqual(other.Attrs, m.Attrs) {
			return set
		}
		if excludes(m.Type, other.Type) {
			if !copied {
				cp = append([]jmark{}, set[:i]...)
				copied = true
			}
		} else if excludes(other.Type, m.Type) {
			return set
		} else {
			if !placed && schemaMarks[other.Type].rank > schemaMarks[m.Type].rank {
				if !copied {
					cp = append([]jmark{}, set[:i]...)
					copied = true
				}
				cp = append(cp, m)
				placed = true
			}
			if copied {
				cp = append(cp, other)
			}
		}
	}
	if !copied {
		cp = append([]jmark{}, set...)
	}
	if !placed {
		cp = append(cp, m)
	}
	return cp
}

// fragmentString is ProseMirror's Fragment.toString.
func fragmentString(kids []*jnode) string {
	parts := make([]string, len(kids))
	for i, k := range kids {
		parts[i] = nodeString(k)
	}
	return "<" + strings.Join(parts, ", ") + ">"
}

func nodeString(n *jnode) string {
	var s string
	if n.Type == "text" {
		s = jsQuote(n.text())
	} else {
		s = n.Type
		if len(n.Content) > 0 {
			parts := make([]string, len(n.Content))
			for i, k := range n.Content {
				parts[i] = nodeString(k)
			}
			s += "(" + strings.Join(parts, ", ") + ")"
		}
	}
	for i := len(n.Marks) - 1; i >= 0; i-- {
		s = n.Marks[i].Type + "(" + s + ")"
	}
	return s
}
