package gui

import "github.com/egoist/mygo/ui"

// FolderNav is the notes' folder tree (and, when tags is set, their tags):
// FolderNav.tsx, shown at the top of the notes list in the console and in
// the macOS layouts' source list. Picking one filters the notes list
// (UIState.ShowNotes). A first cut; the chrome port owns this file.
func (a *App) FolderNav(c *ui.Context, tags bool) {
	if a.Store == nil {
		return
	}
	tree := Load(a, "folders", a.Store.ListFolders)
	if tree == nil {
		return
	}
	ui.Column(c).Gap(1).AlignItems(ui.Stretch).Children(func() {
		if a.NavItem(c.Key("all"), "book-open", "全部笔记", "", a.Section == SecNotes && a.FolderID == "" && a.Tag == "").Clicked() {
			a.ShowNotes("", "")
		}
		for _, f := range tree.Flat {
			if a.NavItem(c.Key(f.ID), "folder", f.Name, "", a.Section == SecNotes && a.FolderID == f.ID).Clicked() {
				a.ShowNotes(f.ID, "")
			}
		}
	})
}
