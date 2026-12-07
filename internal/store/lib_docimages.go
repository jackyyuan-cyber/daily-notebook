package store

import (
	"encoding/json"
	"errors"
	"strings"
)

// Images inside a note's stored document (TipTap JSON), for list
// thumbnails (lib/docImages.ts).

var errBadDoc = errors.New("bad document")

// ImagesOf returns the note's first image as a thumbnail reference
// ("att:<id>" for an attachment, or its http(s) URL; nil for none) and how
// many images it holds. A document that does not parse has none.
func ImagesOf(content string) (thumb *string, count int64) {
	if !strings.Contains(content, `"type":"image"`) {
		return nil, 0
	}
	var doc any
	if err := json.Unmarshal([]byte(content), &doc); err != nil {
		return nil, 0
	}
	var walk func(n any) error
	walk = func(n any) error {
		if n == nil {
			return errBadDoc // n.type of null throws in JavaScript
		}
		obj, ok := n.(map[string]any)
		if !ok {
			return nil
		}
		if obj["type"] == "image" {
			count++
			if thumb == nil {
				attrs, _ := obj["attrs"].(map[string]any)
				id, _ := attrs["attachment"].(string)
				src, _ := attrs["src"].(string)
				if id != "" {
					t := "att:" + id
					thumb = &t
				} else if src != "" {
					thumb = &src
				}
			}
		}
		switch c := obj["content"].(type) {
		case nil:
		case []any:
			for _, child := range c {
				if err := walk(child); err != nil {
					return err
				}
			}
		default:
			return errBadDoc // content.forEach is not a function
		}
		return nil
	}
	if err := walk(doc); err != nil {
		return nil, 0
	}
	return thumb, count
}
