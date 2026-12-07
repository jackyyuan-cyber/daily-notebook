package store

// AttachmentInput is an image pasted or dropped into a note. Notes refer to
// it by id; the bytes live in the database so they sync (and encrypt) like
// everything else.
type AttachmentInput struct {
	Mime   string `json:"mime"`
	Data   []byte `json:"data"`
	Width  int64  `json:"width"`
	Height int64  `json:"height"`
}

// Attachment is a stored image.
type Attachment struct {
	ID string `json:"id"`
	AttachmentInput
}

// SaveAttachment stores an image and returns its id.
func (s *Store) SaveAttachment(a AttachmentInput) (string, error) {
	id := NewID()
	data := a.Data
	if data == nil {
		data = []byte{}
	}
	err := s.write(func(c *Change) error {
		t := s.nowMs()
		_, err := s.exec(`INSERT INTO attachments(id, mime, data, width, height, size, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			id, a.Mime, data, a.Width, a.Height, len(data), t, t)
		c.add("attachments", id)
		return err
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// GetAttachment is a live image by id; nil when there is none.
func (s *Store) GetAttachment(id string) (*Attachment, error) {
	return queryOne[Attachment](s, `SELECT id, mime, data, width, height FROM attachments WHERE id = ? AND `+live, id)
}

// GCAttachments retires images (image blocks, link card pictures) no note
// refers to any more (including notes in the trash), once they are a day
// old so an image pasted a moment ago and not yet saved is never caught.
// The bytes are dropped; the tombstone syncs the deletion. It returns how
// many it retired. Run it only after a complete sync (or with sync off).
func (s *Store) GCAttachments() (int, error) {
	n := 0
	err := s.write(func(c *Change) error {
		t := s.nowMs()
		candidates, err := queryAll[struct {
			ID string `json:"id"`
		}](s, `SELECT id FROM attachments WHERE `+live+` AND created_at < ?`, t-day)
		if err != nil {
			return err
		}
		for _, cand := range candidates {
			// Image blocks hold it as "attachment", link cards' pictures as "imageAttachment".
			ref, err := queryOne[struct {
				N int64 `json:"n"`
			}](s, `SELECT COUNT(*) AS n FROM notes WHERE content LIKE ? OR content LIKE ?`,
				`%"attachment":"`+cand.ID+`"%`, `%"imageAttachment":"`+cand.ID+`"%`)
			if err != nil {
				return err
			}
			if ref != nil && ref.N > 0 {
				continue
			}
			if _, err := s.exec(`UPDATE attachments SET deleted_at = ?, updated_at = ?, data = X'' WHERE id = ?`, t, t, cand.ID); err != nil {
				return err
			}
			c.add("attachments", cand.ID)
			n++
		}
		return nil
	})
	return n, err
}
