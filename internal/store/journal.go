package store

// ListJournal is every live journal entry, newest day first.
func (s *Store) ListJournal() ([]NoteSummary, error) {
	return queryAll[NoteSummary](s,
		`SELECT `+summaryCols+` FROM notes WHERE `+live+` AND kind = 'journal' ORDER BY journal_date DESC`)
}

// ListJournalBetween is journal entries between two dates (both included,
// either nil for open-ended), newest first, at most limit.
func (s *Store) ListJournalBetween(from, to *string, limit int) ([]NoteSummary, error) {
	f, t := "0000-00-00", "9999-99-99"
	if from != nil {
		f = *from
	}
	if to != nil {
		t = *to
	}
	return queryAll[NoteSummary](s, `SELECT `+summaryCols+` FROM notes WHERE `+live+` AND kind = 'journal'
       AND journal_date >= ? AND journal_date <= ? ORDER BY journal_date DESC LIMIT ?`, f, t, limit)
}

// JournalDatesInMonth is the dates (YYYY-MM-DD) of a YYYY-MM month that
// have a non-empty journal entry, as a set.
func (s *Store) JournalDatesInMonth(month string) (map[string]bool, error) {
	rows, err := queryAll[struct {
		JournalDate string `json:"journal_date"`
	}](s, `SELECT journal_date FROM notes WHERE `+live+` AND kind = 'journal' AND journal_date LIKE ?
       AND (`+plainSQL+` <> '' OR image_count > 0)`, month+"-%")
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(rows))
	for _, r := range rows {
		out[r.JournalDate] = true
	}
	return out, nil
}

// FindJournal is the live journal entry of a day, nil when there is none.
func (s *Store) FindJournal(date string) (*Note, error) {
	return queryOne[Note](s, `SELECT *, substr(`+plainSQL+`, 1, 160) AS snippet, length(`+plainSQL+`) AS chars FROM notes WHERE `+live+` AND kind = 'journal' AND journal_date = ? LIMIT 1`, date)
}

// EnsureJournal returns the id of a day's journal entry ("" for today),
// created on first write rather than on view. Its id derives from the date
// ("j-YYYY-MM-DD"), so two devices writing the same day offline meet as one
// row (merged by the sync engine) instead of two hidden copies.
func (s *Store) EnsureJournal(date string) (string, error) {
	if date == "" {
		date = s.today()
	}
	var id string
	err := s.write(func(c *Change) error {
		existing, err := s.FindJournal(date)
		if err != nil {
			return err
		}
		if existing != nil {
			id = existing.ID
			return nil
		}
		id = "j-" + date
		t := s.nowMs()
		// A trashed entry of that day keeps the id: start it over empty.
		_, err = s.exec(`INSERT INTO notes(id, kind, journal_date, created_at, updated_at) VALUES (?, 'journal', ?, ?, ?)
     ON CONFLICT(id) DO UPDATE SET deleted_at = NULL, content = '', plain = '', tags = '', open_tasks = '[]',
       title = '', updated_at = excluded.updated_at`, id, date, t, t)
		c.add("notes", id)
		return err
	})
	if err != nil {
		return "", err
	}
	return id, nil
}
