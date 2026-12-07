package store

import "strings"

// Builds the folder tree from flat rows (lib/folderTree.ts). Pure, so it can
// be tested alone.
//
// Rows come from any device, so the parent links can be broken: a parent may
// be deleted or never have synced, and two devices moving A into B and B into
// A at the same time leave a cycle. Both are repaired here, on read, the same
// way on every device: an orphan becomes top level, and each cycle is cut at
// its member with the smallest id.

// FolderRow is a live folder as read from the database.
type FolderRow struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	ParentID *string `json:"parent_id"`
	// Count is how many live notes it holds (not counting subfolders').
	Count int64 `json:"count"`
}

// FolderNode is a folder in the tree.
type FolderNode struct {
	FolderRow
	// Parent is the effective parent after repair (may differ from ParentID).
	Parent *string `json:"parent"`
	Depth  int     `json:"depth"`
	// Path is the names from the top-level folder down to this one.
	Path     []string      `json:"path"`
	Children []*FolderNode `json:"children"`
}

// Folder is a folder of the tree, as repo.ts exported it.
type Folder = FolderNode

// FolderTree is every live folder.
type FolderTree struct {
	Roots []*FolderNode `json:"roots"`
	// Flat is every folder in display order: each parent before its children.
	Flat []*FolderNode `json:"flat"`
	// ByID finds a folder; it serializes as {} like the TypeScript Map did.
	ByID map[string]*FolderNode `json:"-"`
}

// EmptyTree is a tree with no folders.
func EmptyTree() *FolderTree {
	return &FolderTree{Roots: []*FolderNode{}, Flat: []*FolderNode{}, ByID: map[string]*FolderNode{}}
}

// effectiveParents returns parent ids after dropping orphans and cutting
// cycles ("" for top level).
func effectiveParents(rows []FolderRow) map[string]string {
	parent := make(map[string]string, len(rows))
	has := make(map[string]bool, len(rows))
	for _, r := range rows {
		has[r.ID] = true
		if r.ParentID != nil {
			parent[r.ID] = *r.ParentID
		} else {
			delete(parent, r.ID)
		}
	}
	for _, r := range rows {
		if p, ok := parent[r.ID]; ok && (p == r.ID || !has[p]) {
			delete(parent, r.ID)
		}
	}
	for _, r := range rows {
		// Walk up; meeting a folder already on this walk means a cycle.
		var walk []string
		seen := map[string]bool{}
		cur, ok := r.ID, true
		for ok && !seen[cur] {
			seen[cur] = true
			walk = append(walk, cur)
			cur, ok = parent[cur]
		}
		if ok {
			i := 0
			for walk[i] != cur {
				i++
			}
			cut := walk[i]
			for _, id := range walk[i:] {
				if id < cut {
					cut = id
				}
			}
			delete(parent, cut)
		}
	}
	return parent
}

// BuildTree builds the tree; rows must already be in sibling display order.
func BuildTree(rows []FolderRow) *FolderTree {
	parent := effectiveParents(rows)
	t := EmptyTree()
	var order []*FolderNode
	for _, r := range rows {
		n := &FolderNode{FolderRow: r, Path: []string{}, Children: []*FolderNode{}}
		if p, ok := parent[r.ID]; ok {
			n.Parent = &p
		}
		if _, dup := t.ByID[r.ID]; !dup {
			order = append(order, n)
		} else {
			// A Map keeps a repeated key's first position, with the last value.
			for i, o := range order {
				if o.ID == r.ID {
					order[i] = n
				}
			}
		}
		t.ByID[r.ID] = n
	}
	for _, n := range order {
		if n.Parent != nil {
			p := t.ByID[*n.Parent]
			p.Children = append(p.Children, n)
		} else {
			t.Roots = append(t.Roots, n)
		}
	}
	var visit func(n *FolderNode, depth int, path []string)
	visit = func(n *FolderNode, depth int, path []string) {
		n.Depth = depth
		n.Path = append(append([]string{}, path...), n.Name)
		t.Flat = append(t.Flat, n)
		for _, c := range n.Children {
			visit(c, depth+1, n.Path)
		}
	}
	for _, r := range t.Roots {
		visit(r, 0, nil)
	}
	return t
}

// IsWithin reports whether id is ancestor or sits anywhere below it.
func (t *FolderTree) IsWithin(id, ancestor string) bool {
	for n := t.ByID[id]; n != nil; {
		if n.ID == ancestor {
			return true
		}
		if n.Parent == nil {
			break
		}
		n = t.ByID[*n.Parent]
	}
	return false
}

// SubtreeIDs is id and every folder below it, parents before children;
// empty for an unknown folder.
func (t *FolderTree) SubtreeIDs(id string) []string {
	out := []string{}
	var visit func(n *FolderNode)
	visit = func(n *FolderNode) {
		out = append(out, n.ID)
		for _, c := range n.Children {
			visit(c)
		}
	}
	if n := t.ByID[id]; n != nil {
		visit(n)
	}
	return out
}

// CanMoveFolder reports whether folder id may move under target (nil for
// top level): not a no-op, and not into itself or below itself.
func (t *FolderTree) CanMoveFolder(id string, target *string) bool {
	n := t.ByID[id]
	if n == nil || eqPtr(n.Parent, target) {
		return false
	}
	if target == nil {
		return true
	}
	_, ok := t.ByID[*target]
	return ok && !t.IsWithin(*target, id)
}

// PathLabel is "A / B / C".
func (n *FolderNode) PathLabel() string { return strings.Join(n.Path, " / ") }

func eqPtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
