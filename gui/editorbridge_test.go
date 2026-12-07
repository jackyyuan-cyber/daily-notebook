package gui

import (
	"encoding/json/v2"
	"maps"
	"slices"
	"testing"

	"daily-notebook/internal/store"
)

// toJS encodes v as the bridge does for the page, and decodes it as the
// page's JSON.parse would.
func toJS(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// fromJS decodes what the page sends, as the bridge does.
func fromJS[T any](t *testing.T, js string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(js), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func keysOf(t *testing.T, v any) []string {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("not an object: %#v", v)
	}
	return slices.Sorted(maps.Keys(m))
}

func wantKeys(t *testing.T, what string, v any, want ...string) {
	t.Helper()
	got := keysOf(t, v)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("%s keys:\n got %v\nwant %v", what, got, want)
	}
}

// noteKeys are repo.ts's Note (NoteSummary + content, plain, deleted_at)
// and the open_tasks column quick.ts read from it.
var noteKeys = []string{"id", "kind", "title", "snippet", "folder_id", "journal_date", "pinned", "tags", "thumb",
	"image_count", "chars", "updated_at", "created_at", "content", "plain", "open_tasks", "deleted_at"}

func newBridge(t *testing.T) (*App, *StoreBridge) {
	a := newTestApp(t, LayoutConsole, "light")
	return a, &StoreBridge{a.Store}
}

func TestStoreBridgeNotes(t *testing.T) {
	_, s := newBridge(t)
	id, err := s.st.CreateNote(store.NewNote{})
	if err != nil {
		t.Fatal(err)
	}
	// What the editor saves, as the page sends it.
	patch := fromJS[store.NoteContentPatch](t, `{"content":"{\"type\":\"doc\"}","plain":"你好 world","tags":["a","b"],"openTasks":["buy milk"]}`)
	if patch.Title != nil {
		t.Fatalf("title set without being sent: %q", *patch.Title)
	}
	if err := s.SaveNoteContent(id, patch); err != nil {
		t.Fatal(err)
	}
	if err := s.SetNoteTitle(id, "标题"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetNotePinned(id, true); err != nil {
		t.Fatal(err)
	}
	n, err := s.GetNote(id)
	if err != nil || n == nil {
		t.Fatalf("GetNote: %v %v", n, err)
	}
	js := toJS(t, n).(map[string]any)
	wantKeys(t, "Note", js, noteKeys...)
	for k, want := range map[string]any{
		"id": id, "kind": "note", "title": "标题", "plain": "你好 world", "tags": "a b", "pinned": float64(1),
		"folder_id": nil, "journal_date": nil, "deleted_at": nil, "thumb": nil, "open_tasks": `["buy milk"]`,
	} {
		if js[k] != want {
			t.Errorf("Note.%s = %#v, want %#v", k, js[k], want)
		}
	}

	// A title sent with the content is saved too.
	patch = fromJS[store.NoteContentPatch](t, `{"title":"新","content":"","plain":"","tags":[],"openTasks":[]}`)
	if patch.Title == nil || *patch.Title != "新" {
		t.Fatalf("title not decoded: %v", patch.Title)
	}

	// Folders: null takes a note out of one.
	fid, err := s.st.CreateFolder("工作", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MoveNote(id, fromJS[*string](t, `"`+fid+`"`)); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.GetNote(id); n.FolderID == nil || *n.FolderID != fid {
		t.Fatalf("moved into %v, want %s", n.FolderID, fid)
	}
	tree, err := s.ListFolders()
	if err != nil {
		t.Fatal(err)
	}
	tjs := toJS(t, tree).(map[string]any)
	wantKeys(t, "FolderTree", tjs, "roots", "flat")
	flat := tjs["flat"].([]any)
	if len(flat) != 1 {
		t.Fatalf("flat = %v", flat)
	}
	wantKeys(t, "FolderNode", flat[0], "id", "name", "parent_id", "count", "parent", "depth", "path", "children")
	if f := flat[0].(map[string]any); f["count"] != float64(1) || f["parent_id"] != nil || f["children"] == nil {
		t.Errorf("folder = %v", f)
	}
	if err := s.MoveNote(id, fromJS[*string](t, `null`)); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.GetNote(id); n.FolderID != nil {
		t.Fatalf("still in folder %v", *n.FolderID)
	}

	// Trash and back; a missing note is null.
	if err := s.TrashNote(id); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.GetNote(id); toJS(t, n).(map[string]any)["deleted_at"] == nil {
		t.Fatal("trashed note has no deleted_at")
	}
	if err := s.RestoreNote(id); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.GetNote("nope"); toJS(t, n) != nil {
		t.Fatalf("missing note = %v, want null", n)
	}

	// An empty note goes; one with text stays.
	empty, _ := s.st.CreateNote(store.NewNote{})
	if gone, err := s.DiscardIfEmpty(empty); err != nil || !gone {
		t.Fatalf("DiscardIfEmpty(empty) = %v, %v", gone, err)
	}
	if gone, _ := s.DiscardIfEmpty(id); gone {
		t.Fatal("discarded a note with text")
	}
}

func TestStoreBridgeJournal(t *testing.T) {
	_, s := newBridge(t)
	if n, err := s.FindJournal("2026-03-04"); err != nil || toJS(t, n) != nil {
		t.Fatalf("FindJournal of an empty day = %v, %v", n, err)
	}
	id, err := s.EnsureJournal("2026-03-04")
	if err != nil || id != "j-2026-03-04" {
		t.Fatalf("EnsureJournal = %q, %v", id, err)
	}
	n, err := s.FindJournal("2026-03-04")
	if err != nil || n == nil {
		t.Fatalf("FindJournal = %v, %v", n, err)
	}
	js := toJS(t, n).(map[string]any)
	if js["kind"] != "journal" || js["journal_date"] != "2026-03-04" || js["id"] != id {
		t.Errorf("journal = %v", js)
	}
}

func TestStoreBridgeShareAndFiles(t *testing.T) {
	_, s := newBridge(t)
	id, _ := s.st.CreateNote(store.NewNote{})
	if sh, err := s.GetShare(id); err != nil || toJS(t, sh) != nil {
		t.Fatalf("GetShare of an unshared note = %v, %v", sh, err)
	}
	if err := s.st.SaveShare(id, store.SharePatch{Slug: new("abc"), Public: new(int64(1))}); err != nil {
		t.Fatal(err)
	}
	sh, err := s.GetShare(id)
	if err != nil {
		t.Fatal(err)
	}
	sjs := toJS(t, sh).(map[string]any)
	wantKeys(t, "Share", sjs, "id", "slug", "public", "auto", "published_at", "updated_at")
	if sjs["public"] != float64(1) || sjs["published_at"] != nil {
		t.Errorf("share = %v", sjs)
	}

	// Attachments: the page sends and gets the bytes in base64.
	in := fromJS[store.AttachmentInput](t, `{"mime":"image/png","data":"AQID/w==","width":2,"height":1}`)
	if string(in.Data) != "\x01\x02\x03\xff" {
		t.Fatalf("data decoded as %v", in.Data)
	}
	att, err := s.SaveAttachment(in)
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.GetAttachment(att)
	if err != nil || a == nil {
		t.Fatalf("GetAttachment = %v, %v", a, err)
	}
	ajs := toJS(t, a).(map[string]any)
	wantKeys(t, "Attachment", ajs, "id", "mime", "data", "width", "height")
	if ajs["data"] != "AQID/w==" || ajs["width"] != float64(2) {
		t.Errorf("attachment = %v", ajs)
	}
	if a, _ := s.GetAttachment("nope"); toJS(t, a) != nil {
		t.Fatal("missing attachment is not null")
	}

	m := fromJS[store.MediaRow](t, `{"id":"m1","name":"a.mp4","mime":"video/mp4","file":"m1.mp4","size":10,"width":640,"height":360}`)
	if err := s.SaveMedia(m); err != nil {
		t.Fatal(err)
	}
}

func TestImportLegacy(t *testing.T) {
	a := newTestApp(t, LayoutConsole, "light")
	a.Prefs.Theme = "system"
	values := map[string]string{
		"dn-theme":             "dark",
		"dn-accent":            "blue",
		"dn-layout":            "mail",
		"dn-tabs":              `{"tabs":[{"kind":"note","id":"n1"},{"kind":"journal","date":"2026-01-02"},{"kind":"note"}],"tab":1}`,
		"dn-list-w":            "320",
		"dn-side-w":            "250",
		"dn-split-ratio":       "0.6",
		"dn-outline":           "1",
		"dn-wide-doc":          "0",
		"dn-folders-collapsed": `["f1","f2"]`,
		"dn-ledger-view":       "trips",
		"dn-trip":              "t1",
		"dn-recent-commands":   `["today","sync"]`,
		"dn-quick-draft":       "想法",
	}
	var themes, layouts []string
	a.Svc.SetTheme = func(m string) { themes = append(themes, m) }
	a.Svc.SetLayout = func(l string) { layouts = append(layouts, l) }
	rev := a.Rev

	if !a.importLegacy(values) {
		t.Fatal("first import did nothing")
	}
	p := a.Prefs
	if !p.Imported || p.Theme != "dark" || p.Accent != "blue" || p.Layout != LayoutMail {
		t.Errorf("theme/accent/layout = %q %q %q imported=%v", p.Theme, p.Accent, p.Layout, p.Imported)
	}
	if !slices.Equal(themes, []string{"dark"}) || !slices.Equal(layouts, []string{"mail"}) {
		t.Errorf("applied themes %v layouts %v", themes, layouts)
	}
	if p.ListW != 320 || p.SideW != 250 || p.SplitRatio < 0.59 || p.SplitRatio > 0.61 {
		t.Errorf("sizes = %v %v %v", p.ListW, p.SideW, p.SplitRatio)
	}
	if !p.Outline || p.WideDoc || p.LedgerView != "trips" || p.Trip != "t1" || p.QuickDraft != "想法" {
		t.Errorf("flags = %+v", p)
	}
	if !slices.Equal(p.FoldersCollapsed, []string{"f1", "f2"}) || !slices.Equal(p.RecentCommands, []string{"today", "sync"}) {
		t.Errorf("lists = %v %v", p.FoldersCollapsed, p.RecentCommands)
	}
	// The tabs (the broken one dropped) and the window's state follow.
	want := []Tab{NoteTab("n1"), JournalTab("2026-01-02")}
	if !slices.Equal(a.Tabs, want) || a.Tab != 1 || a.Section != SecJournal || a.JournalDate != "2026-01-02" {
		t.Errorf("tabs = %v at %d, section %s %s", a.Tabs, a.Tab, a.Section, a.JournalDate)
	}
	if !a.Outline || a.WideDoc || a.LedgerView != LedgerTrips || a.TripID != "t1" || a.Rev <= rev {
		t.Errorf("state: outline %v wide %v ledger %v trip %q rev %d", a.Outline, a.WideDoc, a.LedgerView, a.TripID, a.Rev)
	}
	// Saved as it is now, the tabs stay.
	a.persist()
	if !slices.Equal(a.Prefs.Tabs, want) {
		t.Errorf("persisted tabs = %v", a.Prefs.Tabs)
	}

	// Only once.
	if a.importLegacy(map[string]string{"dn-theme": "light"}) {
		t.Fatal("second import ran")
	}
	if a.Prefs.Theme != "dark" {
		t.Errorf("theme changed by a second import: %q", a.Prefs.Theme)
	}
}

func TestImportLegacyKeepsWhatIsMissing(t *testing.T) {
	a := newTestApp(t, LayoutGlass, "light")
	before := a.Prefs
	if !a.importLegacy(map[string]string{"dn-tabs": "not json", "dn-list-w": "abc", "dn-accent": "nope"}) {
		t.Fatal("import did nothing")
	}
	p := a.Prefs
	if p.Layout != LayoutGlass || p.Theme != "light" || p.ListW != before.ListW || p.Accent != DefaultAccent {
		t.Errorf("prefs changed: %+v", p)
	}
	if len(a.Tabs) == 0 {
		t.Error("no tabs left")
	}
}
