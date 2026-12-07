package mcptools

// What is stored next to a document (content.ts changeOf): its JSON, its
// text for search and previews, its #tags and its open tasks.

import (
	"encoding/json"
	"strings"
)

type editorChange struct {
	JSON      string
	Text      string
	Prose     string
	Tags      []string
	OpenTasks []string
}

// changeOfDoc is markdown.ts changeOfDoc: the document as the editor saves it.
func changeOfDoc(doc *jnode) (editorChange, error) {
	d := doc.copy()
	if len(d.Content) == 0 {
		d.Content = []*jnode{{Type: "paragraph"}}
	}
	n, err := fromJSON(d)
	if err != nil {
		return editorChange{}, err
	}
	text := getText(n, false)
	text = jsTrim(multiNewline.replaceAll(text, "\n"))
	prose := getText(n, true)
	return editorChange{
		JSON:      n.jsonString(),
		Text:      text,
		Prose:     prose,
		Tags:      extractTags(prose),
		OpenTasks: openTasksOf(n),
	}, nil
}

var multiNewline = mustRe(`\n{2,}`, "g")

// getText is Tiptap's getText(doc, { blockSeparator: "\n", textSerializers }).
// prose leaves out spreadsheets, PDFs, attachments and link cards.
func getText(doc *jnode, prose bool) string {
	var b strings.Builder
	pos := 0
	var walk func(n *jnode, first bool)
	walk = func(n *jnode, first bool) {
		isBlock := !inGroup(n.Type, "inline")
		if isBlock && !first {
			b.WriteString("\n")
		}
		if s, ok := textSerializer(n, prose); ok {
			b.WriteString(s)
			return
		}
		if n.Type == "text" {
			b.WriteString(n.text())
			return
		}
		for _, c := range n.Content {
			walk(c, false)
		}
	}
	for i, c := range doc.Content {
		walk(c, i == 0 && pos == 0)
	}
	return b.String()
}

func textSerializer(n *jnode, prose bool) (string, bool) {
	switch n.Type {
	case "hardBreak":
		return "\n", true
	case "sheet":
		if prose {
			return "", true
		}
		return workbookText(n.Attrs), true
	case "pdf":
		if prose {
			return "", true
		}
		return n.Attrs.jsString("name") + "\n" + n.Attrs.jsString("text"), true
	case "attachment":
		if prose {
			return "", true
		}
		return n.Attrs.jsString("name"), true
	case "linkCard":
		if prose {
			return "", true
		}
		var parts []string
		for _, k := range []string{"title", "href", "description"} {
			if n.Attrs.truthy(k) {
				parts = append(parts, n.Attrs.jsString(k))
			}
		}
		return strings.Join(parts, "\n"), true
	}
	return "", false
}

// jsString is String(value) of an attribute ("null" for null, as a template literal writes it).
func (a attrList) jsString(k string) string {
	v, ok := a.get(k)
	if !ok {
		return "undefined"
	}
	return rawJSString(v)
}

func rawJSString(v json.RawMessage) string {
	s := string(v)
	if s == "" {
		return "undefined"
	}
	switch s[0] {
	case '"':
		var x string
		_ = json.Unmarshal(v, &x)
		return x
	case '{':
		return "[object Object]"
	case '[':
		var arr []json.RawMessage
		_ = json.Unmarshal(v, &arr)
		parts := make([]string, len(arr))
		for i, e := range arr {
			if string(e) != "null" {
				parts[i] = rawJSString(e)
			}
		}
		return strings.Join(parts, ",")
	}
	if s[0] == '-' || (s[0] >= '0' && s[0] <= '9') {
		var f float64
		if json.Unmarshal(v, &f) == nil {
			return jsNumber(f)
		}
	}
	return s
}

// workbookText is lib/sheets.ts workbookText: every visible cell, capped.
func workbookText(a attrList) string {
	v, ok := a.get("data")
	if !ok {
		return ""
	}
	var wb struct {
		Sheets []struct {
			Rows [][]json.RawMessage `json:"rows"`
		} `json:"sheets"`
	}
	_ = json.Unmarshal(v, &wb)
	const limit = 20000
	var parts []string
	n := 0
	for _, s := range wb.Sheets {
		for _, r := range s.Rows {
			var cells []string
			for _, c := range r {
				if rawTruthy(c) {
					cells = append(cells, rawJSString(c))
				}
			}
			line := strings.Join(cells, " ")
			if line == "" {
				continue
			}
			parts = append(parts, line)
			n += utf16Len(line)
			if n > limit {
				return strings.Join(parts, "\n")
			}
		}
	}
	return strings.Join(parts, "\n")
}

var (
	tagRe      = mustRe(`(^|\s)#([^\s#.,，。、;；:：!！?？()（）\[\]【】《》〈〉「」『』"'“”‘’]+)`, "gu")
	allDigitRe = mustRe(`^\d+$`, "")
)

// extractTags is tags.ts extractTags.
func extractTags(text string) []string {
	out := []string{}
	seen := map[string]bool{}
	for i := 0; i <= len(text); {
		c := tagRe.execAt(text, i)
		if c == nil {
			break
		}
		name := text[c[4]:c[5]]
		if !allDigitRe.test(name) && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
		i = c[1]
		if c[1] == c[0] {
			i++
		}
	}
	return out
}

func textOf(n *jnode) string {
	if n.Type == "taskList" {
		return ""
	}
	if n.text() != "" {
		return n.text()
	}
	var b strings.Builder
	for _, c := range n.Content {
		b.WriteString(textOf(c))
	}
	return b.String()
}

// openTasksOf is content.ts openTasksOf.
func openTasksOf(doc *jnode) []string {
	out := []string{}
	var walk func(n *jnode)
	walk = func(n *jnode) {
		if n.Type == "taskItem" && !n.Attrs.truthy("checked") {
			if t := jsTrim(textOf(n)); t != "" {
				out = append(out, t)
			}
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(doc)
	return out
}
