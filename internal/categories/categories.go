// Package categories is the ledger's category tree (ported from
// ios/tools/ledger/categories.ts): two levels, a group (餐饮) and its subcategories (午餐). A
// record stores one key, a group's ("未细分") or a sub's. Keys are unique
// across both levels and both types, and the old flat keys (food, snack,
// salary…) are kept as groups or subs, so old records still resolve.
//
// categories.json is generated from the TypeScript table (its icons named by
// their lucide file, which gui.Icon looks up).
package categories

import (
	_ "embed"
	"encoding/json"
	"strings"
)

// Category is a group or a subcategory.
type Category struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// Py are pinyin initials (and aliases), space-separated, for typing "wc" → 午餐.
	Py    string `json:"py"`
	Icon  string `json:"icon"`
	Color string `json:"color"` // "#rrggbb"
	Type  string `json:"type"`  // "expense" or "income"
	// Group is the key of the group; equals Key for a group.
	Group string `json:"group"`
}

// Group is a group and its subcategories.
type Group struct {
	Category
	Subs []Category `json:"subs"`
}

//go:embed categories.json
var data []byte

var (
	byType = map[string][]Group{}
	all    = map[string]Category{}
	groups = map[string]*Group{}
)

func init() {
	if err := json.Unmarshal(data, &byType); err != nil {
		panic(err)
	}
	for _, t := range []string{"expense", "income"} {
		gs := byType[t]
		for i := range gs {
			g := &gs[i]
			groups[g.Key] = g
			all[g.Key] = g.Category
			for _, c := range g.Subs {
				all[c.Key] = c
			}
		}
	}
}

// Of lists a type's groups ("expense" or "income"), in order.
func Of(txType string) []Group { return byType[txType] }

// Unsorted is the list filter for only the records left at the group itself
// (未细分); the bare group key means the whole group.
func Unsorted(group string) string { return "=" + group }

func bare(key string) string { return strings.TrimPrefix(key, "=") }

// Get returns any key, group or sub; an unknown one shows as its own key under 其他.
func Get(key string) Category {
	if c, ok := all[bare(key)]; ok {
		return c
	}
	o := groups["other"].Category
	o.Key, o.Label, o.Py = key, key, ""
	return o
}

// Known reports whether key names a category.
func Known(key string) bool { _, ok := all[bare(key)]; return ok }

// GroupOf is the group a key belongs to (itself, for a group).
func GroupOf(key string) Group {
	if g, ok := groups[Get(key).Group]; ok {
		return *g
	}
	return *groups["other"]
}

// IsGroup reports whether key is a group's.
func IsGroup(key string) bool { _, ok := groups[key]; return ok }

// FullLabel is "餐饮 · 午餐", or just "餐饮" for a group.
func FullLabel(key string) string {
	c := Get(key)
	if strings.HasPrefix(key, "=") {
		return c.Label + " · 未细分"
	}
	if _, known := all[key]; IsGroup(key) || !known {
		return c.Label
	}
	return GroupOf(key).Label + " · " + c.Label
}

// In reports whether a record's key falls under a list filter (see Unsorted).
func In(key, filter string) bool {
	return key == bare(filter) || IsGroup(filter) && GroupOf(key).Key == filter
}

// OfType reports whether a key can be used for this type of record.
func OfType(key, txType string) bool { c, ok := all[key]; return ok && c.Type == txType }

// KeysNamed lists every key whose name contains q, for full-text search
// over records. A matching group brings its subs, so "餐饮" finds 午餐 too.
func KeysNamed(q string) []string {
	s := strings.ToLower(strings.TrimSpace(q))
	if s == "" {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	add := func(k string) {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for _, t := range []string{"expense", "income"} {
		for _, g := range byType[t] {
			whole := strings.Contains(strings.ToLower(g.Label), s)
			if whole {
				add(g.Key)
			}
			for _, c := range g.Subs {
				if whole || strings.Contains(strings.ToLower(c.Label), s) {
					add(c.Key)
				}
			}
		}
	}
	return out
}

func hit(c Category, s string) bool {
	if strings.Contains(strings.ToLower(c.Label), s) {
		return true
	}
	for _, w := range strings.Split(c.Py, " ") {
		if strings.HasPrefix(w, s) {
			return true
		}
	}
	return false
}

// Search lists the matches for a typed filter, flat and in order. Empty
// gives just the groups; a group that matches brings all its subs along.
func Search(txType, query string) []Category {
	s := strings.ToLower(strings.TrimSpace(query))
	var out []Category
	for _, g := range byType[txType] {
		switch {
		case s == "":
			out = append(out, g.Category)
		case hit(g.Category, s):
			out = append(out, g.Category)
			out = append(out, g.Subs...)
		default:
			for _, c := range g.Subs {
				if hit(c, s) {
					out = append(out, c)
				}
			}
		}
	}
	return out
}
