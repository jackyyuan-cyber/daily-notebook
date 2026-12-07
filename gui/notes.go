package gui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The notes list (NoteList in src/features/notes/Notes.tsx): the folders in
// the console, the dense rows, ⌘/⇧-click picking for batch actions, the
// row's menu and dragging rows onto folders. The note itself shows in the
// editor panes (DocArea).

func init() {
	registerSection(SecNotes, func(a *App) SectionView { return &notesSection{a: a} })
}

type notesSection struct {
	a *App
	// anchor is the row a ⇧-click extends from: the last plain or ⌘-click.
	anchor string
	// opened is set once the list opened its first note on a first visit.
	opened bool
	// reveal is a row to scroll into view in this frame (arrow keys).
	reveal string
}

func (s *notesSection) notes() []store.NoteSummary {
	a := s.a
	if a.Store == nil {
		return nil
	}
	f := store.NoteFilter{FolderID: a.FolderID, Tag: a.Tag}
	return Load(a, "nl-notes:"+a.FolderID+"|"+a.Tag, func() ([]store.NoteSummary, error) { return a.Store.ListNotes(f) })
}

// nlFolders is the folder tree, never nil.
func nlFolders(a *App) *store.FolderTree {
	if a.Store == nil {
		return store.EmptyTree()
	}
	t := Load(a, "nl-folders", a.Store.ListFolders)
	if t == nil {
		return store.EmptyTree()
	}
	return t
}

// folder is the folder in view, nil for all notes or a tag.
func (s *notesSection) folder() *store.FolderNode {
	if s.a.FolderID == "" {
		return nil
	}
	return nlFolders(s.a).ByID[s.a.FolderID]
}

// ListTitle: the macOS layouts have no title bar to say which folder or tag this is.
func (s *notesSection) ListTitle() string {
	a := s.a
	if a.Layout() == LayoutConsole {
		return "笔记"
	}
	if a.Tag != "" {
		return "#" + a.Tag
	}
	if f := s.folder(); f != nil {
		return f.Name
	}
	return "全部笔记"
}

// ListCount is the count beside the title (.col-count).
func (s *notesSection) ListCount() string { return strconv.Itoa(len(s.notes())) }

func (s *notesSection) ListActions(c *ui.Context) {
	a := s.a
	folder := s.folder()
	tip := "新建笔记  ⌘N"
	if folder != nil && a.Tag == "" {
		tip = "在「" + folder.Name + "」新建笔记  ⌘N"
	}
	if a.IconBtn(c.Key("nl-new"), "square-pen", tip, CtlSm).Clicked() {
		a.NewNote()
	}
	// Outside a folder, ⌄ picks where the new note goes.
	tree := nlFolders(a)
	if folder == nil && len(tree.Flat) > 0 {
		p := a.P()
		b := ui.ButtonBase(c.Key("nl-new-pick")).Size(14, CtlSm).Margin(0, 0, 0, -4).Radius(Radius).Label("新建到文件夹…").Tooltip("新建到文件夹…")
		color := p.Text3
		if b.Hovered() {
			b.Background(p.Hover)
			color = p.Text
		}
		b.Children(func() { ui.Icon(c, Icon("chevron-down")).Size(12, 12).TextColor(color) })
		b.Menu(func(m *ui.Menu) {
			for _, f := range tree.Flat {
				if nlIcon(m.Item(nlIndent(f.Depth)+f.Name).ID(f.ID), "folder").Chosen() {
					id := f.ID
					s.newNoteIn(&id)
				}
			}
			m.Separator()
			if m.Item("不放入文件夹").ID("none").Shortcut(ui.Super, ui.KeyN).Chosen() {
				s.newNoteIn(nil)
			}
		})
	}
}

// newNoteIn makes a note in a folder (nil: none), shows that folder and
// opens the note in a tab of its own (newNote(folderId) in Notes.tsx).
func (s *notesSection) newNoteIn(folder *string) {
	a := s.a
	if a.Store == nil {
		return
	}
	id, err := a.Store.CreateNote(store.NewNote{FolderID: folder})
	if err != nil {
		a.Toast("新建笔记失败")
		return
	}
	fid := ""
	if folder != nil {
		fid = *folder
	}
	if a.Section != SecNotes || a.Tag != "" || a.FolderID != fid {
		a.ShowNotes(fid, "")
	}
	// A new note always gets its own tab, so what you were reading stays open.
	a.OpenNote(id, true)
	a.Rev++
}

func (s *notesSection) List(c *ui.Context) {
	a := s.a
	notes := s.notes()
	tree := nlFolders(a)
	batching := len(a.Selected) > 1

	// First visit with no note open: show the newest, so the page isn't blank.
	if !s.opened && len(notes) > 0 {
		s.opened = true
		if !slices.ContainsFunc(a.Tabs, Tab.IsNote) {
			a.OpenNote(notes[0].ID, false)
			c.Invalidate()
		}
	}
	s.keys(c, notes, batching)

	ui.Column(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		// The macOS layouts keep the folders in their sidebar.
		if a.Layout() == LayoutConsole {
			s.folderPane(c)
		}
		sc := ui.Scroll(c.Key("nl-rows:"+a.FolderID+"|"+a.Tag)).Grow(1).MinHeight(0).Padding(4, 4, 12, 4)
		sc.Children(func() {
			ui.Column(c).AlignItems(ui.Stretch).Children(func() {
				for i := range notes {
					s.row(c, notes, i, tree, batching)
				}
			})
			if len(notes) == 0 {
				title := "还没有笔记"
				switch {
				case a.Tag != "":
					title = "没有带这个标签的笔记"
				case s.folder() != nil:
					title = "文件夹是空的"
				}
				a.Empty(c, title, func() {
					if a.Btn(c, "新建笔记", "square-pen").Clicked() {
						a.NewNote()
					}
				})
			}
		})
		if batching {
			s.batchBar(c, tree)
		}
	})
	s.reveal = ""
}

// folderPane is the console's folders over the notes, dragged to a height
// at its bottom edge; it always leaves the list 120 DIPs (FOLDERS_ROOM).
func (s *notesSection) folderPane(c *ui.Context) {
	a := s.a
	p := a.P()
	pane := ui.Scroll(c.Key("nl-folders")).Shrink(0).Padding(4, 4, 8, 4).BorderWidth(0, 0, 1, 0).BorderColor(p.Border)
	if a.Prefs.FoldersH > 0 {
		pane.Height(a.Prefs.FoldersH)
	} else {
		pane.MaxHeightPercent(42)
	}
	pane.Children(func() { a.FolderNav(c, true) })
	h := ui.Box(c.Key("nl-folders-resizer")).Height(5).Margin(-3, 0, -2, 0).ZIndex(2).Cursor(ui.CursorResizeNS).Label("调整高度")
	if _, dy, ok := h.Dragged(); ok {
		cur := a.Prefs.FoldersH
		if cur == 0 {
			cur = pane.Bounds().H
		}
		_, ch := c.Size()
		room := max(60, ch-a.Layout().Titlebar()-TabsH-120)
		a.Prefs.FoldersH = min(room, max(60, cur+dy))
	}
	if h.DoubleClicked() {
		a.Prefs.FoldersH = 0
	}
	if h.Hovered() || h.Dragging() {
		h.Children(func() { ui.Box(c).Absolute().Left(0).Right(0).Top(2).Height(1).Background(p.AccentLine) })
	}
}

// keys: ↑ and ↓ open the note above or below (useListKeys); Esc drops a
// batch selection.
func (s *notesSection) keys(c *ui.Context, notes []store.NoteSummary, batching bool) {
	a := s.a
	if c.FocusTakesText() || a.SearchOpen || a.Settings != "" || a.QuickTxOpen || a.ShareNoteID != "" || nlBusy(a) {
		return
	}
	if batching && c.Shortcut(0, ui.KeyEscape) {
		a.Selected = nil
		return
	}
	if len(notes) == 0 {
		return
	}
	step := a.listStep(c)
	if step == 0 {
		return
	}
	i := slices.IndexFunc(notes, func(n store.NoteSummary) bool { return n.ID == a.NoteID })
	next := 0
	switch {
	case step > 0:
		next = min(i+1, len(notes)-1)
	case i >= 0:
		next = max(i-1, 0)
	}
	s.anchor = notes[next].ID
	a.Selected = nil
	a.OpenNote(notes[next].ID, false)
	s.reveal = notes[next].ID
}

// nlBusy reports whether a dialog of this module is open over the window.
func nlBusy(a *App) bool {
	return Local(a, "tr-confirm", func() *trashConfirm { return &trashConfirm{} }).open
}

func (s *notesSection) click(id string, mods ui.Modifiers, notes []store.NoteSummary) {
	a := s.a
	switch {
	case mods&ui.Alt != 0:
		t := NoteTab(id)
		a.OpenSplit(&t)
	case mods&(ui.Super|ui.Ctrl) != 0:
		base := a.Selected
		if len(base) == 0 && a.NoteID != "" {
			base = []string{a.NoteID}
		}
		s.anchor = id
		if slices.Contains(base, id) {
			a.Selected = slices.DeleteFunc(slices.Clone(base), func(x string) bool { return x == id })
		} else {
			a.Selected = append(slices.Clone(base), id)
		}
	case mods&ui.Shift != 0:
		idx := func(x string) int {
			return slices.IndexFunc(notes, func(n store.NoteSummary) bool { return n.ID == x })
		}
		from := -1
		if s.anchor != "" {
			from = idx(s.anchor)
		}
		if from < 0 && a.NoteID != "" {
			from = idx(a.NoteID)
		}
		to := idx(id)
		if from < 0 {
			from = to
		}
		lo, hi := min(from, to), max(from, to)
		a.Selected = nil
		for _, n := range notes[lo : hi+1] {
			a.Selected = append(a.Selected, n.ID)
		}
	default:
		s.anchor = id
		a.Selected = nil
		a.OpenNote(id, false)
	}
}

// row is .dense-row: the title and time on the first line; the folder,
// tags and length on a quieter second one.
func (s *notesSection) row(c *ui.Context, notes []store.NoteSummary, i int, tree *store.FolderTree, batching bool) {
	a := s.a
	if a.Layout() == LayoutMail {
		s.mailRow(c, notes, i, tree, batching) // layout_mail.go
		return
	}
	p := a.P()
	n := notes[i]
	active := n.ID == a.NoteID && !batching
	picked := batching && slices.Contains(a.Selected, n.ID)
	r := ui.ButtonBase(c.Key(n.ID)).Column().FillWidth().MinHeight(48).Padding(6, 8).Gap(2).Radius(RadiusSm).
		AlignItems(ui.Stretch).Justify(ui.Center).Label(nlTitle(n.Title))
	glass, mac := a.Layout() == LayoutGlass, a.Layout() == LayoutMac
	switch {
	case mac:
		s.macRowLook(r, active, picked) // layout_mac.go
	case picked:
		r.Background(p.AccentSoft).InsetShadow(0, 0, 0, 1, p.AccentLine)
	case glass:
		r.Radius(RadiusLg)
		a.glassRowStates(r, active)
	case active && a.consoleMotion():
		// A tile sliding from row to row, its accent mark with it (selTile).
	case active:
		r.Background(p.Selected)
	case r.Hovered():
		r.Background(p.Hover)
	}
	a.fadeHover(r)
	if n.Snippet != "" {
		r.Tooltip(n.Snippet)
	}
	// Dragged onto a folder (or the trash) in the sidebar: the batch when
	// the row is one of it, else this note.
	ids := []string{n.ID}
	if picked {
		ids = slices.Clone(a.Selected)
	}
	r.Drag(NoteDrag{IDs: ids})
	if r.Dragging() {
		r.Opacity(0.4)
	}
	if s.reveal == n.ID {
		r.ScrollIntoView()
	}
	r.Children(func() {
		if mac {
			s.macRowBody(c, notes, i, tree, active, batching)
			return
		}
		switch {
		case active && glass:
			a.glassSelection(c, a.glassListScope(), RadiusLg)
		case active && a.consoleMotion():
			a.selTile(c, r, "notes", RadiusSm, true)
		case active:
			ui.Box(c).Absolute().Left(0).Top(8).Bottom(8).Width(2).Radius(1).Background(p.Accent).PassThrough()
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
			if n.Pinned != 0 {
				ui.Icon(c, Icon("pin")).Size(11, 11).TextColor(p.Text3).Shrink(0)
			}
			color := p.Text
			if n.Title == "" {
				color = p.Text3
			}
			Txt(c, nlTitle(n.Title), Fs, color).SingleLine().Grow(1).MinWidth(0)
			Txt(c, store.RelativeTime(n.UpdatedAt), FsXs, p.Text3).FontFeatures("tnum").NoWrap().Shrink(0).Padding(0, 0, 0, 8)
		})
		var folder *store.FolderNode
		if a.FolderID == "" && n.FolderID != nil {
			folder = tree.ByID[*n.FolderID]
		}
		tags := nlTags(n.Tags)
		if folder == nil && tags == "" && n.Chars <= 0 {
			return
		}
		ui.Row(c).Height(16).Gap(8).AlignItems(ui.Center).MinWidth(0).Children(func() {
			if folder != nil {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).MaxWidthPercent(50).Children(func() {
					ui.Icon(c, Icon("folder")).Size(11, 11).TextColor(p.Text3).Opacity(0.8).Shrink(0)
					Txt(c, folder.Name, FsXs, p.Text3).SingleLine().MinWidth(0)
				})
			}
			if tags != "" {
				Txt(c, tags, FsXs, p.Text3).SingleLine().MinWidth(0).Shrink(1)
			}
			ui.Spacer(c)
			if n.Chars > 0 {
				Txt(c, nlChars(n.Chars), FsXs, p.Text4).FontFeatures("tnum").NoWrap().Shrink(0).Tooltip(fmt.Sprintf("%d 字", n.Chars))
			}
		})
	})
	if r.Clicked() {
		s.click(n.ID, r.ClickModifiers(), notes)
	}
	// The middle button opens it in a new tab.
	r.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerUp && ev.Button == 2 && !ev.Canceled {
			a.OpenNote(n.ID, true)
		}
	})
	r.ContextMenu(func(m *ui.Menu) { s.rowMenu(c, m, notes, i, tree) })
}

// rowMenu is noteMenu: open, pin, share, move, trash.
func (s *notesSection) rowMenu(c *ui.Context, m *ui.Menu, notes []store.NoteSummary, i int, tree *store.FolderTree) {
	a := s.a
	n := notes[i]
	if nlIcon(m.Item("在新标签页打开").ID("tab"), "app-window").Chosen() {
		a.OpenNote(n.ID, true)
	}
	if nlIcon(m.Item("在右侧打开").ID("split"), "columns-2").Chosen() {
		t := NoteTab(n.ID)
		a.OpenSplit(&t)
	}
	m.Separator()
	pinLabel, pinIcon := "置顶", "pin"
	if n.Pinned != 0 {
		pinLabel, pinIcon = "取消置顶", "pin-off"
	}
	if nlIcon(m.Item(pinLabel).ID("pin"), pinIcon).Chosen() && a.Store != nil {
		_ = a.Store.SetNotePinned(n.ID, n.Pinned == 0)
		a.Rev++
	}
	shareLabel := "分享为网页…"
	if a.Store != nil {
		if sh, _ := a.Store.GetShare(n.ID); sh != nil && sh.Public != 0 {
			shareLabel = "分享设置…"
		}
	}
	if nlIcon(m.Item(shareLabel).ID("share"), "globe").Chosen() {
		a.ShareNoteID = n.ID
	}
	m.Separator()
	for _, f := range tree.Flat {
		if n.FolderID != nil && *n.FolderID == f.ID {
			continue
		}
		if nlIcon(m.Item("移到「"+f.PathLabel()+"」").ID("move:"+f.ID), "folder-input").Chosen() {
			s.move([]string{n.ID}, f)
		}
	}
	if n.FolderID != nil {
		if nlIcon(m.Item("移出文件夹").ID("move:"), "folder-input").Chosen() {
			s.move([]string{n.ID}, nil)
		}
	}
	m.Separator()
	if nlIcon(m.Item("移到回收站").ID("trash").Danger(), "trash-2").Chosen() {
		next := ""
		if i+1 < len(notes) {
			next = notes[i+1].ID
		} else if i > 0 {
			next = notes[i-1].ID
		}
		nlTrash(a, c, []string{n.ID}, next)
	}
}

// move puts notes in folder f (nil: out of their folder) and says so.
func (s *notesSection) move(ids []string, f *store.FolderNode) {
	a := s.a
	if a.Store == nil {
		return
	}
	var to *string
	if f != nil {
		to = &f.ID
	}
	for _, id := range ids {
		_ = a.Store.MoveNote(id, to)
	}
	a.Rev++
	switch {
	case len(ids) > 1 && f != nil:
		a.Selected = nil
		a.Toast(fmt.Sprintf("已将 %d 篇移到「%s」", len(ids), f.PathLabel()))
	case len(ids) > 1:
		a.Selected = nil
		a.Toast(fmt.Sprintf("已将 %d 篇移出文件夹", len(ids)))
	case f != nil:
		a.Toast("已移到「" + f.PathLabel() + "」")
	default:
		a.Toast("已移出文件夹")
	}
}

// nlTrash moves notes to the trash and offers undo (trashNoteWithUndo,
// trashNotesWithUndo). The active tab showing a trashed note moves on to
// next, the list's neighbor; other tabs and the split showing them close.
func nlTrash(a *App, c *ui.Context, ids []string, next string) {
	if a.Store == nil || len(ids) == 0 {
		return
	}
	for _, id := range ids {
		_ = a.Store.TrashNote(id)
	}
	if t := a.ActiveTab(); len(ids) == 1 && next != "" && t != nil && t.IsNote() && t.ID == ids[0] && a.Section == SecNotes {
		a.OpenNote(next, false)
	}
	a.CloseTabsFor(func(t Tab) bool { return t.IsNote() && slices.Contains(ids, t.ID) })
	a.Selected = nil
	a.Rev++
	msg := "已移到回收站"
	if len(ids) > 1 {
		msg = fmt.Sprintf("已将 %d 篇移到回收站", len(ids))
	}
	c.ToastAction(msg, "撤销", func() {
		for _, id := range ids {
			_ = a.Store.RestoreNote(id)
		}
		a.Rev++
	})
}

// batchBar acts on the notes picked with ⌘/⇧-click.
func (s *notesSection) batchBar(c *ui.Context, tree *store.FolderTree) {
	a := s.a
	p := a.P()
	sel := slices.Clone(a.Selected)
	ui.Row(c).Height(40).Shrink(0).Gap(4).Padding(0, 8, 0, 12).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(p.AccentLine).Background(p.AccentSoft).Children(func() {
		Txt(c, fmt.Sprintf("已选 %d 篇", len(sel)), FsSm, p.Accent).FontWeight(600).FontFeatures("tnum").NoWrap()
		ui.Spacer(c)
		nlGhostBtn(a, c.Key("nl-batch-move"), "移动", "folder-input", false).Menu(func(m *ui.Menu) {
			for _, f := range tree.Flat {
				if nlIcon(m.Item(nlIndent(f.Depth)+f.Name).ID(f.ID), "folder").Chosen() {
					s.move(sel, f)
				}
			}
			if len(tree.Flat) > 0 {
				m.Separator()
			}
			if m.Item("移出文件夹").ID("none").Chosen() {
				s.move(sel, nil)
			}
		})
		if nlGhostBtn(a, c.Key("nl-batch-pin"), "置顶", "pin", false).Clicked() && a.Store != nil {
			for _, id := range sel {
				_ = a.Store.SetNotePinned(id, true)
			}
			a.Selected = nil
			a.Rev++
		}
		if nlGhostBtn(a, c.Key("nl-batch-trash"), "删除", "trash-2", true).Clicked() {
			nlTrash(a, c, sel, "")
		}
		if a.IconBtn(c.Key("nl-batch-x"), "x", "取消选择  esc", CtlSm).Clicked() {
			a.Selected = nil
		}
	})
}

func (s *notesSection) Page(c *ui.Context) { s.a.DocArea(c) }

// nlTitle is a note's title, 无标题 when it has none.
func nlTitle(t string) string {
	if t == "" {
		return "无标题"
	}
	return t
}

// nlTags is a note's tags as "#a #b".
func nlTags(tags string) string {
	var out []string
	for _, t := range strings.Fields(tags) {
		out = append(out, "#"+t)
	}
	return strings.Join(out, " ")
}

// nlChars is the length for the row's meta line: 309 字 / 1.4万 字.
func nlChars(n int64) string {
	if n < 10_000 {
		return fmt.Sprintf("%d 字", n)
	}
	s := strconv.FormatFloat(float64(n)/10_000, 'f', 1, 64)
	return strings.TrimSuffix(s, ".0") + "万 字"
}

// nlIndent indents a folder in a menu by its depth.
func nlIndent(depth int) string { return strings.Repeat("    ", depth) }

var nlMenuIcons sync.Map // icon name → *mygo.MenuIcon (nil when it failed)

// nlIcon gives a menu item a lucide icon.
func nlIcon(it *ui.MenuItem, name string) *ui.MenuItem {
	v, ok := nlMenuIcons.Load(name)
	if !ok {
		mi, err := mygo.NewMenuIconSVG(Icon(name), true)
		if err != nil {
			mi = nil
		}
		v, _ = nlMenuIcons.LoadOrStore(name, mi)
	}
	if mi, _ := v.(*mygo.MenuIcon); mi != nil {
		it.Icon(mi)
	}
	return it
}

// nlGhostBtn is .btn.ghost.sm (with .danger): a borderless 24-high button
// of 12px text and an optional icon.
func nlGhostBtn(a *App, c *ui.Context, label, icon string, danger bool) ui.Element {
	p := a.P()
	b := ui.ButtonBase(c).Height(CtlSm).Padding(0, 8).Gap(4).Radius(Radius).Shrink(0)
	color := p.Text2
	if b.Hovered() {
		b.Background(p.Hover)
		color = p.Text
		if danger {
			color = p.Red
		}
	}
	if b.Pressed() {
		b.Background(p.Active)
	}
	b.Children(func() {
		if icon != "" {
			ui.Icon(c, Icon(icon)).Size(13, 13).TextColor(color)
		}
		Txt(c, label, FsSm, color).FontWeight(500).NoWrap()
	})
	return b
}

// nlSmallBtn is .btn.sm: a bordered 24-high button.
func nlSmallBtn(a *App, c *ui.Context, label, icon string) ui.Element {
	p := a.P()
	b := ui.ButtonBase(c).Height(CtlSm).Padding(0, 8).Gap(4).Radius(Radius).Shrink(0).
		Border(1, p.BorderStrong).Background(p.BgMain)
	if b.Hovered() {
		b.Background(mix(p.BgMain, p.Text, 0.96))
	}
	b.Children(func() {
		if icon != "" {
			ui.Icon(c, Icon(icon)).Size(13, 13).TextColor(p.Text2)
		}
		Txt(c, label, FsSm, p.Text).FontWeight(500).NoWrap()
	})
	return b
}
