package store

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf16"
)

// SearchHit is one search result.
type SearchHit struct {
	// Type is note, journal, todo or transaction.
	Type    string  `json:"type"`
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	Snippet string  `json:"snippet"`
	Date    *string `json:"date"`
	// Category is a transaction's category key.
	Category string `json:"category,omitempty"`
}

var likeEscape = regexp.MustCompile(`[%_]`)

// Search finds q in live notes and journal entries (30, by title or text),
// todos (15) and ledger records (15, by note, or by category: records store
// category keys, so the caller resolves names: categories are the keys
// whose name matches q, and label turns a key into its name; nil label
// shows keys).
func (s *Store) Search(q string, categories []string, label func(key string) string) ([]SearchHit, error) {
	if label == nil {
		label = func(k string) string { return k }
	}
	like := "%" + likeEscape.ReplaceAllString(q, `\$0`) + "%"
	notes, err := queryAll[struct {
		ID          string  `json:"id"`
		Kind        string  `json:"kind"`
		Title       string  `json:"title"`
		Plain       string  `json:"plain"`
		JournalDate *string `json:"journal_date"`
	}](s, `SELECT id, kind, title, plain, journal_date FROM notes
     WHERE `+live+` AND (title LIKE ? ESCAPE '\' OR plain LIKE ? ESCAPE '\')
     ORDER BY updated_at DESC LIMIT 30`, like, like)
	if err != nil {
		return nil, err
	}
	todos, err := queryAll[struct {
		ID      string  `json:"id"`
		Title   string  `json:"title"`
		Note    string  `json:"note"`
		DueDate *string `json:"due_date"`
	}](s, `SELECT id, title, note, due_date FROM todos
     WHERE `+live+` AND (title LIKE ? ESCAPE '\' OR note LIKE ? ESCAPE '\') ORDER BY updated_at DESC LIMIT 15`, like, like)
	if err != nil {
		return nil, err
	}
	inCats := ""
	if len(categories) > 0 {
		inCats = " OR category IN (" + strings.Repeat("?, ", len(categories)-1) + "?)"
	}
	txs, err := queryAll[struct {
		ID       string `json:"id"`
		Category string `json:"category"`
		Note     string `json:"note"`
		Date     string `json:"date"`
		Amount   int64  `json:"amount"`
	}](s, `SELECT id, category, note, date, amount FROM transactions
     WHERE `+live+` AND (note LIKE ? ESCAPE '\'`+inCats+`) ORDER BY date DESC LIMIT 15`, append([]any{like}, strArgs(categories)...)...)
	if err != nil {
		return nil, err
	}
	out := make([]SearchHit, 0, len(notes)+len(todos)+len(txs))
	for _, n := range notes {
		out = append(out, SearchHit{Type: n.Kind, ID: n.ID, Title: n.Title, Snippet: around(n.Plain, q), Date: n.JournalDate})
	}
	for _, t := range todos {
		out = append(out, SearchHit{Type: "todo", ID: t.ID, Title: t.Title, Snippet: around(t.Note, q), Date: t.DueDate})
	}
	for _, t := range txs {
		title := t.Note
		if title == "" {
			title = label(t.Category)
		}
		date := t.Date
		out = append(out, SearchHit{
			Type: "transaction", ID: t.ID, Title: title,
			Snippet:  fmt.Sprintf("%s · ¥%.2f", label(t.Category), float64(t.Amount)/100),
			Date:     &date,
			Category: t.Category,
		})
	}
	return out, nil
}

// around is up to 80 UTF-16 units of text around q's first match (case
// insensitive), starting up to 24 before it with "…" when cut; the start of
// text when q is not in it. Counted in UTF-16 units like the TypeScript.
func around(text, q string) string {
	u := utf16.Encode([]rune(text))
	lt := utf16.Encode([]rune(strings.ToLower(text)))
	lq := utf16.Encode([]rune(strings.ToLower(q)))
	slice := func(a, b int) string {
		a, b = min(a, len(u)), min(b, len(u))
		return string(utf16.Decode(u[a:b]))
	}
	i := indexUnits(lt, lq)
	if i < 0 {
		return slice(0, 80)
	}
	start := max(0, i-24)
	prefix := ""
	if start > 0 {
		prefix = "…"
	}
	return prefix + slice(start, start+80)
}

func indexUnits(s, sub []uint16) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		match := true
		for j := range sub {
			if s[i+j] != sub[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}
