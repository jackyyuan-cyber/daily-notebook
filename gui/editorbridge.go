package gui

import (
	"context"

	"github.com/egoist/mygo"
)

// The services the editor page calls (docs/native-gui.md): Editor, for what
// a pane shows and the navigation the page asks for, and Store, the data the
// page reads and writes. The editor page's port fills Store in.

// Editor is bound for the editor pages.
type Editor struct{ a *App }

// BindEditor binds the editor page's services to the app.
func BindEditor(a *App) {
	mygo.Bind(&Editor{a})
}

// Doc is what the calling pane shows.
func (e *Editor) Doc(ctx context.Context) EditorDoc {
	var d EditorDoc
	mygo.RunOnMain(func() { d = e.a.docFor(e.a.PaneOf(mygo.CallerPage(ctx))) })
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
