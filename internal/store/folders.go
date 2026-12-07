package store

import "fmt"

// ListFolders is every live folder as a tree, with live note counts; broken
// parent links are repaired on read.
func (s *Store) ListFolders() (*FolderTree, error) {
	rows, err := queryAll[FolderRow](s,
		`SELECT f.id, f.name, f.parent_id,
       (SELECT COUNT(*) FROM notes n WHERE n.folder_id = f.id AND n.deleted_at IS NULL) AS count
     FROM folders f WHERE f.`+live+` ORDER BY f.sort, f.created_at`)
	if err != nil {
		return nil, err
	}
	return BuildTree(rows), nil
}

// CreateFolder adds a folder under parentID (nil for top level), last among
// its siblings, and returns its id.
func (s *Store) CreateFolder(name string, parentID *string) (string, error) {
	id := NewID()
	err := s.write(func(c *Change) error {
		t := s.nowMs()
		_, err := s.exec(`INSERT INTO folders(id, name, parent_id, sort, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			id, name, parentID, t, t, t)
		c.add("folders", id)
		return err
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// RenameFolder renames a folder.
func (s *Store) RenameFolder(id, name string) error {
	return s.write(func(c *Change) error {
		_, err := s.exec(`UPDATE folders SET name = ?, updated_at = ? WHERE id = ?`, name, s.nowMs(), id)
		c.add("folders", id)
		return err
	})
}

// MoveFolder moves a folder under another (nil for top level), placing it
// last there. It returns false, changing nothing, if that would put it
// inside itself (or it is already there).
func (s *Store) MoveFolder(id string, parentID *string) (bool, error) {
	moved := false
	err := s.write(func(c *Change) error {
		tree, err := s.ListFolders()
		if err != nil {
			return err
		}
		if !tree.CanMoveFolder(id, parentID) {
			return nil
		}
		t := s.nowMs()
		if _, err := s.exec(`UPDATE folders SET parent_id = ?, sort = ?, updated_at = ? WHERE id = ?`, parentID, t, t, id); err != nil {
			return err
		}
		moved = true
		c.add("folders", id)
		return nil
	})
	return moved, err
}

// DeleteFolder deletes a folder with all its subfolders. Every note inside
// any of them goes to the trash, where it can still be restored.
func (s *Store) DeleteFolder(id string) error {
	return s.write(func(c *Change) error {
		tree, err := s.ListFolders()
		if err != nil {
			return err
		}
		ids := tree.SubtreeIDs(id)
		if len(ids) == 0 {
			ids = append(ids, id)
		}
		t := s.nowMs()
		m := marks(len(ids))
		args := append([]any{t, t}, strArgs(ids)...)
		err = s.tx([]sqliteStatement{
			stmt(fmt.Sprintf(`UPDATE notes SET deleted_at = ?, updated_at = ? WHERE folder_id IN (%s) AND %s`, m, live), args...),
			stmt(fmt.Sprintf(`UPDATE folders SET deleted_at = ?, updated_at = ? WHERE id IN (%s)`, m), args...),
		})
		c.add("notes")
		c.add("folders", ids...)
		return err
	})
}
