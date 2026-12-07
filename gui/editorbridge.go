package gui

import (
	"context"

	"github.com/egoist/mygo"
)

// The services the editor page calls (docs/native-gui.md): Editor, for what
// a pane shows and the navigation the page asks for, and Store
// (editorbridge_store.go), the data the page reads and writes.

// Editor is bound for the editor pages.
type Editor struct{ a *App }

// BindEditor binds the editor page's services to the app.
func BindEditor(a *App) {
	mygo.Bind(&Editor{a})
	mygo.BindAs("Store", &StoreBridge{a.Store})
}

// Doc is what the calling pane shows.
func (e *Editor) Doc(ctx context.Context) EditorDoc {
	var d EditorDoc
	mygo.RunOnMain(func() { d = e.a.pageDoc(e.a.PaneOf(mygo.CallerPage(ctx))) })
	return d
}

// Report gives the status bar the active document's word count and save state.
func (e *Editor) Report(ctx context.Context, words int, saving bool) {
	pane := e.a.PaneOf(mygo.CallerPage(ctx))
	e.a.Update(func() {
		if pane == "main" {
			e.a.Doc = &DocStats{Words: words, Saving: saving}
		}
	})
}

// OpenNote opens a note, in a new tab when asked.
func (e *Editor) OpenNote(id string, newTab bool) { e.a.Update(func() { e.a.OpenNote(id, newTab) }) }

// OpenJournal opens one day's journal.
func (e *Editor) OpenJournal(date string, newTab bool) {
	e.a.Update(func() { e.a.OpenJournal(date, newTab) })
}

// Command runs one of the app's commands by id.
func (e *Editor) Command(id string) { e.a.Update(func() { e.a.RunCommand(id) }) }

// Toast shows a short message over the window.
func (e *Editor) Toast(msg string) { e.a.Toast(msg) }

// Changed tells the window the page wrote to the store, so lists refresh.
func (e *Editor) Changed() { e.a.Update(func() { e.a.Rev++ }) }

// Share opens the share dialog of a note.
func (e *Editor) Share(noteId string) { e.a.Update(func() { e.a.ShareNoteID = noteId }) }

// SetWide switches between the wide and the narrow column.
func (e *Editor) SetWide(on bool) { e.a.Update(func() { e.a.WideDoc = on }) }

// SetOutline shows or hides the outline beside notes.
func (e *Editor) SetOutline(on bool) { e.a.Update(func() { e.a.Outline = on }) }

// OpenSplit shows a document in the split pane, to the right.
func (e *Editor) OpenSplit(t Tab) {
	e.a.Update(func() {
		if t.valid() {
			e.a.OpenSplit(&t)
		}
	})
}

// CloseSplit closes the split pane.
func (e *Editor) CloseSplit() { e.a.Update(func() { e.a.OpenSplit(nil) }) }

// NoteGone closes the tabs of a note the page trashed or discarded.
func (e *Editor) NoteGone(id string) {
	e.a.Update(func() {
		e.a.CloseTabsFor(func(t Tab) bool { return t.IsNote() && t.ID == id })
	})
}

// Focus gives the calling page the keyboard, as when it opens a new note
// with the caret in its title.
func (e *Editor) Focus(ctx context.Context) {
	if p := mygo.CallerPage(ctx); p != nil {
		if wv := p.WebView(); wv != nil {
			wv.Focus()
		}
	}
}
