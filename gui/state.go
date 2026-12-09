package gui

import "time"

// The window's navigation state and its actions, as src/store/ui.ts had them.
// Views read these fields and call the methods; every method runs on the main
// thread (from the view, or through App.Update).

// Section is a module of the app.
type Section string

const (
	SecJournal Section = "journal"
	SecNotes   Section = "notes"
	SecTodos   Section = "todos"
	SecLedger  Section = "ledger"
	SecMail    Section = "mail"
	SecTrash   Section = "trash"
)

// Sections in the rail's order, with their names and icons.
var Sections = []struct {
	ID    Section
	Label string
	Icon  string
	Go    string // the G-then-letter jump
}{
	{SecJournal, "日记", "calendar-days", "D"},
	{SecNotes, "笔记", "file-text", "N"},
	{SecTodos, "待办", "circle-check", "T"},
	{SecLedger, "记账", "wallet", "L"},
	{SecMail, "邮件", "mail", "M"},
	{SecTrash, "废纸篓", "trash-2", "R"},
}

// Tab is a document open in the editor area: a note, or one day's journal.
type Tab struct {
	Kind string `json:"kind"` // "note" or "journal"
	ID   string `json:"id,omitempty"`
	Date string `json:"date,omitempty"`
}

// Key identifies the tab's document.
func (t Tab) Key() string {
	if t.Kind == "note" {
		return "n:" + t.ID
	}
	return "j:" + t.Date
}

func NoteTab(id string) Tab      { return Tab{Kind: "note", ID: id} }
func JournalTab(date string) Tab { return Tab{Kind: "journal", Date: date} }
func (t Tab) IsNote() bool       { return t.Kind == "note" }
func (t Tab) Same(o Tab) bool    { return t.Key() == o.Key() }
func (t *Tab) valid() bool {
	return t != nil && (t.Kind == "note" && t.ID != "" || t.Kind == "journal" && t.Date != "")
}
func today() string              { return time.Now().Format("2006-01-02") }
func monthOf(date string) string { return date[:7] }
func sectionOfTab(t Tab) Section {
	return map[bool]Section{true: SecNotes, false: SecJournal}[t.IsNote()]
}
func isDocSection(s Section) bool { return s == SecNotes || s == SecJournal }
func kindOf(s Section) (string, bool) {
	switch s {
	case SecNotes:
		return "note", true
	case SecJournal:
		return "journal", true
	}
	return "", false
}

// TodoFilter is a todo list's filter, or "notes" for the open tasks in notes.
type TodoFilter string

// LedgerView is what the ledger shows: by month, trips, or subscriptions.
type LedgerView string

const (
	LedgerMonth LedgerView = "month"
	LedgerTrips LedgerView = "trips"
	LedgerSubs  LedgerView = "subs"
)

// TripItem is what the ledger's page shows for the selected trip: its
// settings ("edit"), a plan line, or a bill (PlanID prefills one from a plan).
type TripItem struct {
	Kind   string // "edit", "plan" or "expense"
	ID     string
	PlanID string
}

// SettingsPage is a page of the settings dialog.
type SettingsPage string

// DocStats are the word count and save state of the active document, for
// the status bar, which the editor page reports.
type DocStats struct {
	Words  int
	Saving bool
}

// UIState is what ui.ts's store held.
type UIState struct {
	Section Section
	// Notes filter: a folder id, a tag, or neither for all notes.
	FolderID string
	Tag      string
	// NoteID is the note in the active tab, for the list's highlight;
	// JournalDate the day in the journal's.
	NoteID      string
	JournalDate string
	Tabs        []Tab
	Tab         int // the active tab, -1 for none
	// Split is a second document shown to the right of the active one.
	Split *Tab
	// Selected are notes picked with ⌘/⇧-click for a batch action.
	Selected    []string
	TrashID     string
	TodoFilter  TodoFilter
	TodoID      string
	LedgerMonth string
	// TxID is a transaction, "new" for the add form, "" for the stats view.
	TxID        string
	LedgerCat   string
	LedgerScope string // "all", "daily" or a trip id
	LedgerView  LedgerView
	TripID      string // "new" while creating one
	TripItem    *TripItem
	SubID       string // "new" while adding one
	SubEditing  bool

	PanelCollapsed bool
	Outline        bool
	WideDoc        bool
	Focus          bool

	SearchOpen   bool
	SearchSeed   string // "" to search, ">" for commands
	SearchTarget string // "main" or "split"
	QuickTxOpen  bool
	Settings     SettingsPage // "" when closed

	// ShareNoteID opens the share dialog of a note ("" when closed).
	ShareNoteID string

	Doc *DocStats
	// Rev is bumped after every write so views re-query.
	Rev int
}

func newUIState(p *Prefs) UIState {
	s := UIState{
		JournalDate: today(),
		TodoFilter:  "today",
		LedgerMonth: monthOf(today()),
		LedgerScope: "all",
		LedgerView:  LedgerMonth,
		TripID:      p.Trip,
		Outline:     p.Outline,
		WideDoc:     p.WideDoc,
		Tab:         -1,
	}
	if v := LedgerView(p.LedgerView); v == LedgerTrips || v == LedgerSubs {
		s.LedgerView = v
	}
	for _, t := range p.Tabs {
		if t.valid() {
			s.Tabs = append(s.Tabs, t)
		}
	}
	if len(s.Tabs) == 0 {
		// First run: today's journal.
		s.Tabs = []Tab{JournalTab(today())}
	}
	s.Tab = min(max(p.TabAt, 0), len(s.Tabs)-1)
	t := s.Tabs[s.Tab]
	s.Section = sectionOfTab(t)
	if t.IsNote() {
		s.NoteID = t.ID
	} else {
		s.JournalDate = t.Date
	}
	// A window made again (a new layout, a restart) opens where the last one was.
	switch sec := Section(p.Reopen); sec {
	case SecNotes, SecJournal, SecTodos, SecLedger, SecMail, SecTrash:
		s.Go(sec)
	}
	s.PanelCollapsed = p.PanelCollapsed
	return s
}

// show makes tab i the active one, switching between notes and journal when
// a document section is in view.
func (s *UIState) show(tabs []Tab, i int) {
	s.Tabs = tabs
	if i < 0 || i >= len(tabs) {
		s.Tab, s.NoteID = -1, ""
		return
	}
	s.Tab = i
	t := tabs[i]
	doc := isDocSection(s.Section)
	if t.IsNote() {
		s.NoteID = t.ID
		if doc {
			s.Section = SecNotes
		}
	} else {
		s.JournalDate = t.Date
		if doc {
			s.Section = SecJournal
		}
	}
}

// place puts t in the tab strip: an existing tab is reused; otherwise it
// replaces the active tab when that one is of the same kind (browsing the
// list doesn't pile up tabs), or goes right after it.
func place(tabs []Tab, active int, t Tab, newTab bool) ([]Tab, int) {
	for i, x := range tabs {
		if x.Same(t) {
			return tabs, i
		}
	}
	if !newTab && active >= 0 && active < len(tabs) && tabs[active].Kind == t.Kind {
		next := append([]Tab(nil), tabs...)
		next[active] = t
		return next, active
	}
	at := min(active+1, len(tabs))
	next := append(append(append([]Tab(nil), tabs[:at]...), t), tabs[at:]...)
	return next, at
}

// ActiveTab is the active tab, or nil.
func (s *UIState) ActiveTab() *Tab {
	if s.Tab < 0 || s.Tab >= len(s.Tabs) {
		return nil
	}
	return &s.Tabs[s.Tab]
}

// Go shows a section.
func (s *UIState) Go(sec Section) {
	s.Section, s.Selected = sec, nil
	if !isDocSection(sec) {
		s.Focus, s.Split = false, nil
	}
	// Coming back to a document section brings its last tab forward.
	want, ok := kindOf(sec)
	cur := s.ActiveTab()
	if ok && (cur == nil || cur.Kind != want) {
		i := -1
		for k := len(s.Tabs) - 1; k >= 0; k-- {
			if s.Tabs[k].Kind == want {
				i = k
			}
		}
		switch {
		case i >= 0:
			s.show(s.Tabs, i)
		case want == "journal":
			tabs, at := place(s.Tabs, s.Tab, JournalTab(today()), true)
			s.show(tabs, at)
		default:
			s.NoteID = ""
		}
	}
}

// ShowNotes shows the notes of a folder or a tag, or all of them.
func (s *UIState) ShowNotes(folderID, tag string) {
	s.Go(SecNotes)
	s.FolderID, s.Tag, s.Selected = folderID, tag, nil
}

// OpenNote opens a note in place of the current tab, or in a new one. An
// empty id says the note went away: its tab closes.
func (s *UIState) OpenNote(id string, newTab bool) {
	if id == "" {
		for i, t := range s.Tabs {
			if t.IsNote() && t.ID == s.NoteID {
				s.CloseTab(i)
				return
			}
		}
		s.NoteID = ""
		return
	}
	t := NoteTab(id)
	if s.Split != nil && s.Split.Same(t) {
		s.Split = nil
	}
	tabs, i := place(s.Tabs, s.Tab, t, newTab)
	s.Section = SecNotes
	s.show(tabs, i)
	s.Section = SecNotes
}

// OpenJournal opens one day's journal.
func (s *UIState) OpenJournal(date string, newTab bool) {
	t := JournalTab(date)
	if s.Split != nil && s.Split.Same(t) {
		s.Split = nil
	}
	tabs, i := place(s.Tabs, s.Tab, t, newTab)
	s.Section = SecJournal
	s.show(tabs, i)
	s.Section = SecJournal
}

// ActivateTab makes tab i the active one.
func (s *UIState) ActivateTab(i int) {
	if i < 0 || i >= len(s.Tabs) {
		return
	}
	if !isDocSection(s.Section) {
		s.Section = SecNotes
	}
	s.show(s.Tabs, i)
}

// CloseTab closes tab i (-1: the active one).
func (s *UIState) CloseTab(i int) {
	if i < 0 {
		i = s.Tab
	}
	if i < 0 || i >= len(s.Tabs) {
		return
	}
	tabs := append(append([]Tab(nil), s.Tabs[:i]...), s.Tabs[i+1:]...)
	next := s.Tab
	switch {
	case i < s.Tab:
		next = s.Tab - 1
	case i == s.Tab:
		next = min(i, len(tabs)-1)
	}
	s.show(tabs, next)
}

// CloseTabsFor closes the tabs pred picks, the split pane's too.
func (s *UIState) CloseTabsFor(pred func(Tab) bool) {
	var tabs []Tab
	keep := -1
	active := s.ActiveTab()
	for _, t := range s.Tabs {
		if !pred(t) {
			if active != nil && t.Same(*active) {
				keep = len(tabs)
			}
			tabs = append(tabs, t)
		}
	}
	if s.Split != nil && pred(*s.Split) {
		s.Split = nil
	}
	if len(tabs) == len(s.Tabs) {
		return
	}
	if keep < 0 {
		keep = min(s.Tab, len(tabs)-1)
	}
	s.show(tabs, keep)
}

// MoveTab drags a tab to another place in the strip.
func (s *UIState) MoveTab(from, to int) {
	if from == to || from < 0 || from >= len(s.Tabs) || to < 0 || to >= len(s.Tabs) {
		return
	}
	active := s.ActiveTab()
	var key string
	if active != nil {
		key = active.Key()
	}
	tabs := append([]Tab(nil), s.Tabs...)
	t := tabs[from]
	tabs = append(tabs[:from], tabs[from+1:]...)
	tabs = append(tabs[:to], append([]Tab{t}, tabs[to:]...)...)
	s.Tabs = tabs
	for i, x := range tabs {
		if x.Key() == key {
			s.Tab = i
		}
	}
}

// OpenSplit shows a second document to the right, or closes it (nil).
func (s *UIState) OpenSplit(t *Tab) {
	if t != nil {
		if a := s.ActiveTab(); a != nil && a.Same(*t) {
			return
		}
	}
	s.Split, s.Focus = t, false
}

// SetFocus enters or leaves focus mode, which only documents have.
func (s *UIState) SetFocus(on bool) {
	if on && !isDocSection(s.Section) {
		s.Go(SecJournal)
	}
	s.Focus = on
	if on {
		s.Split = nil
	}
}

func (s *UIState) SetTodoFilter(f TodoFilter) { s.TodoFilter, s.TodoID = f, "" }
func (s *UIState) SetLedgerMonth(m string)    { s.LedgerMonth, s.TxID = m, "" }
func (s *UIState) OpenSub(id string, editing bool) {
	s.SubID, s.SubEditing = id, editing
}

// SetSearchOpen opens the palette: seed ">" lists commands; target "split"
// opens the pick in the split pane.
func (s *UIState) SetSearchOpen(open bool, seed, target string) {
	if target == "" {
		target = "main"
	}
	s.SearchOpen, s.SearchSeed, s.SearchTarget = open, seed, target
}
