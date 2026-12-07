package mcptools

import (
	"encoding/json"

	"daily-notebook/internal/store"
)

// DocPatch is what saving content, a document's JSON, stores, as the editor
// page saves it (content.ts changeOf): the document as the editor's schema
// writes it, its text for search and previews, its #tags and its open
// tasks. The native editor saves through it.
func DocPatch(content string) (store.NoteContentPatch, error) {
	root, err := decodeNode(json.RawMessage(content))
	if err != nil {
		return store.NoteContentPatch{}, err
	}
	ch, err := changeOfDoc(root)
	if err != nil {
		return store.NoteContentPatch{}, err
	}
	return store.NoteContentPatch{Content: ch.JSON, Plain: ch.Text, Tags: ch.Tags, OpenTasks: ch.OpenTasks}, nil
}
