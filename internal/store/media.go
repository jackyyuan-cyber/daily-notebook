package store

// MediaRow is a video: the bytes are a file in PathUserData/media (too
// large for a row); this row names it and syncs like any other.
type MediaRow struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Mime   string `json:"mime"`
	File   string `json:"file"`
	Size   int64  `json:"size"`
	Width  int64  `json:"width"`
	Height int64  `json:"height"`
}

// SaveMedia records a video whose file is already in place.
func (s *Store) SaveMedia(m MediaRow) error {
	return s.write(func(c *Change) error {
		t := s.nowMs()
		_, err := s.exec(`INSERT INTO media(id, name, mime, file, size, width, height, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			m.ID, m.Name, m.Mime, m.File, m.Size, m.Width, m.Height, t, t)
		c.add("media", m.ID)
		return err
	})
}

// RetireUnusedMedia retires videos no note refers to (trash included), a
// day after they were added, and returns the files of every retired video
// (now and before) so the caller can delete them from this device.
func (s *Store) RetireUnusedMedia() ([]string, error) {
	var files []string
	err := s.write(func(c *Change) error {
		t := s.nowMs()
		rows, err := queryAll[struct {
			ID string `json:"id"`
		}](s, `SELECT id FROM media WHERE `+live+` AND created_at < ?`, t-day)
		if err != nil {
			return err
		}
		for _, r := range rows {
			ref, err := queryOne[struct {
				N int64 `json:"n"`
			}](s, `SELECT COUNT(*) AS n FROM notes WHERE content LIKE ?`, `%"media":"`+r.ID+`"%`)
			if err != nil {
				return err
			}
			if ref == nil || ref.N == 0 {
				if _, err := s.exec(`UPDATE media SET deleted_at = ?, updated_at = ? WHERE id = ?`, t, t, r.ID); err != nil {
					return err
				}
				c.add("media", r.ID)
			}
		}
		gone, err := queryAll[struct {
			File string `json:"file"`
		}](s, `SELECT file FROM media WHERE deleted_at IS NOT NULL`)
		if err != nil {
			return err
		}
		files = make([]string, len(gone))
		for i, g := range gone {
			files[i] = g.File
		}
		return nil
	})
	return files, err
}

// MediaIDByFile is the ID of the live video stored as file, "" for none:
// what a video written back as Markdown ([视频：…](media:file)) refers to.
func (s *Store) MediaIDByFile(file string) (string, error) {
	r, err := queryOne[struct {
		ID string `json:"id"`
	}](s, `SELECT id FROM media WHERE `+live+` AND file = ? LIMIT 1`, file)
	if err != nil || r == nil {
		return "", err
	}
	return r.ID, nil
}
