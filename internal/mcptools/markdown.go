package mcptools

// Notes are Tiptap documents; agents read and write them as Markdown
// (src/mcp/markdown.ts). The conversion follows the note editor's extensions,
// so a note written here is what pasting the Markdown into the app gives.

import (
	"encoding/json"
	"strings"
)

// parseStored is a stored content column as a document (older rows may hold
// plain text).
func parseStored(content string) *jnode {
	if content == "" {
		return &jnode{Type: "doc", Content: []*jnode{}}
	}
	if json.Valid([]byte(content)) && strings.HasPrefix(jsTrimStart(content), "{") {
		if d, err := decodeNode(json.RawMessage(content)); err == nil && d != nil && d.Type == "doc" {
			return d
		}
	}
	lines := strings.Split(content, "\n")
	doc := &jnode{Type: "doc", Content: make([]*jnode, len(lines))}
	for i, l := range lines {
		if l == "" {
			doc.Content[i] = &jnode{Type: "paragraph"}
		} else {
			doc.Content[i] = &jnode{Type: "paragraph", Content: []*jnode{textNode(l)}}
		}
	}
	return doc
}

// markdownToBlocks is Markdown as top-level blocks, checked against the schema.
func markdownToBlocks(md string) ([]*jnode, error) {
	var blocks []*jnode
	if jsTrim(md) != "" {
		blocks = parseMarkdownDoc(md).Content
	}
	check := blocks
	if len(check) == 0 {
		check = []*jnode{{Type: "paragraph"}}
	}
	if _, err := normalizeDoc(&jnode{Type: "doc", Content: check}); err != nil {
		return nil, err
	}
	if blocks == nil {
		blocks = []*jnode{}
	}
	return blocks, nil
}

func isEmptyParagraph(n *jnode) bool {
	return n != nil && n.Type == "paragraph" && len(n.Content) == 0
}

// trimTrailing is blocks without the empty paragraphs at the end.
func trimTrailing(blocks []*jnode) []*jnode {
	out := append([]*jnode(nil), blocks...)
	for len(out) > 0 && isEmptyParagraph(out[len(out)-1]) {
		out = out[:len(out)-1]
	}
	if out == nil {
		out = []*jnode{}
	}
	return out
}
