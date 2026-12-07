package gui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// NoteDrag is what the notes list drags: the notes picked (one, or the
// batch). Folders, 全部笔记 and 回收站 take it:
//
//	row.Drag(NoteDrag{IDs: ids})
type NoteDrag struct{ IDs []string }

// folderDrag is a folder dragged onto another, or the 文件夹 header for the
// top level.
type folderDrag struct{ ID string }

// navDrop is either, for a folder row, which takes both: an element takes
// values of one type.
type navDrop interface{ navDrop() }

func (NoteDrag) navDrop()   {}
func (folderDrag) navDrop() {}

// folderNav is FolderNav's own state.
type folderNav struct {
	// adding names a new folder under parent ("" for top level).
	adding    bool
	addParent string
	renaming  string
	draft     string
	// over is the drop target under a drag and since when, to unfold a
	// folded folder held under it.
	over      string
	overSince time.Time
	// deleting asks before a folder goes.
	deleting *store.FolderNode
	// unfolded is the folder whose way was last unfolded to.
	unfolded string
}

const folderIndent = 14

// FolderNav is the notes' folder tree and, when tags is set, their tags:
// filters for the notes list (UIState.ShowNotes). The console shows it at
// the top of the notes list, the macOS layouts in their source list (with
// tags false: the source list lists them itself).
func (a *App) FolderNav(c *ui.Context, tags bool) {
	if a.Store == nil {
		return
	}
	p := a.P()
	st := Local(a, "folder-nav", func() *folderNav { return &folderNav{} })
	tree := a.folderTree()
	look := a.navLookHere()
	a.unfoldTo(st, tree)

	var root ui.Element
	if look.mac || a.Section == SecNotes {
		// The console's notes list puts the folders in a pane of its own
		// (folderPane), which scrolls them and rules them off.
		root = ui.Column(c.Key("folder-nav")).AlignItems(ui.Stretch)
	} else {
		root = ui.Scroll(c.Key("folder-nav")).Shrink(1).MaxHeightPercent(42).Padding(4, 4, 8, 4).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Border)
	}
	navHovered := root.Hovered()
	// With no nesting anywhere, leave out the caret column entirely.
	nested := slices.ContainsFunc(tree.Flat, func(n *store.FolderNode) bool { return len(n.Children) > 0 })
	pad := func(depth int) float32 {
		v := float32(8 + depth*folderIndent)
		if nested {
			v -= 4
		}
		return v
	}
	var after func()
	root.Children(func() {
		ui.Column(c).AlignItems(ui.Stretch).Children(func() {
			allActive := a.Section == SecNotes && a.FolderID == "" && a.Tag == ""
			all := a.navRow(c.Key("all"), look, "book-open", "全部笔记", allActive, st.over == "all", 8, nil, nil)
			if look.mac {
				all.Tooltip("全部笔记  G N")
			}
			a.dropTarget(c, st, all, tree, "all", true, nil, false, nil)
			if all.Clicked() {
				a.ShowNotes("", "")
			}

			mt := float32(8)
			if look.mac {
				mt = 12
			}
			head := a.navGroupHeader(c, "文件夹", mt)
			if st.over == "folders-root" {
				head.Background(p.AccentSoft).InsetShadow(0, 0, 0, 1, p.Accent)
			}
			a.dropTarget(c, st, head, tree, "folders-root", false, nil, true, nil)
			head.Children(func() {
				add := a.toolBtn(c, "folder-plus", "新建文件夹", btnShape{CtlSm, CtlSm, Radius, 13}, false)
				if !navHovered && !add.Focused() {
					add.Opacity(0)
				}
				if add.Clicked() {
					a.startAdding(st, "")
				}
			})

			var node func(f *store.FolderNode)
			node = func(f *store.FolderNode) {
				open := !slices.Contains(a.Prefs.FoldersCollapsed, f.ID)
				if st.renaming == f.ID {
					a.folderInput(c.Key("rename:"+f.ID), st, pad(f.Depth), func(name string) {
						if name != "" && name != f.Name {
							if err := a.Store.RenameFolder(f.ID, name); err != nil {
								a.Toast("重命名失败")
							}
						}
					})
				} else if f := a.folderRow(c.Key(f.ID), st, tree, f, look, nested, open, pad(f.Depth)); f != nil {
					after = f
				}
				if open {
					for _, ch := range f.Children {
						node(ch)
					}
				}
				if st.adding && st.addParent == f.ID {
					a.folderInput(c.Key("add:"+f.ID), st, pad(f.Depth+1), func(name string) { a.createFolder(name, f.ID) })
				}
			}
			for _, f := range tree.Roots {
				node(f)
			}
			if st.adding && st.addParent == "" {
				a.folderInput(c.Key("add:"), st, pad(0), func(name string) { a.createFolder(name, "") })
			}
			if len(tree.Flat) == 0 && !st.adding {
				muted := look
				muted.muted = true
				r := a.navRow(c.Key("new-folder"), muted, "folder-plus", "新建文件夹", false, false, 8, nil, nil)
				if r.Clicked() {
					a.startAdding(st, "")
				}
			}
			if tags {
				a.tagChips(c)
			}
		})
	})
	if after != nil {
		after()
	}
}

// unfoldTo opens the folded folders above the active one, once each time
// it changes.
func (a *App) unfoldTo(st *folderNav, tree *store.FolderTree) {
	id := ""
	if a.Section == SecNotes {
		id = a.FolderID
	}
	if id == st.unfolded {
		return
	}
	st.unfolded = id
	for n := tree.ByID[id]; n != nil && n.Parent != nil; n = tree.ByID[*n.Parent] {
		a.setFolded(*n.Parent, false)
	}
}

// setFolded folds or unfolds a folder, remembered on this device.
func (a *App) setFolded(id string, folded bool) {
	has := slices.Contains(a.Prefs.FoldersCollapsed, id)
	switch {
	case folded && !has:
		a.Prefs.FoldersCollapsed = append(slices.Clone(a.Prefs.FoldersCollapsed), id)
	case !folded && has:
		a.Prefs.FoldersCollapsed = slices.DeleteFunc(slices.Clone(a.Prefs.FoldersCollapsed), func(x string) bool { return x == id })
	}
}

func (a *App) startAdding(st *folderNav, parent string) {
	if parent != "" {
		a.setFolded(parent, false)
	}
	st.adding, st.addParent, st.renaming, st.draft = true, parent, "", ""
}

func (a *App) createFolder(name, parent string) {
	if name == "" {
		return
	}
	var pp *string
	if parent != "" {
		pp = &parent
	}
	id, err := a.Store.CreateFolder(name, pp)
	if err != nil {
		a.Toast("新建文件夹失败")
		return
	}
	a.ShowNotes(id, "")
}

// folderRow is one folder: its caret, name and "new note here", a drag
// source and a drop target, with its menu. What it returns runs once the
// tree is built.
func (a *App) folderRow(c *ui.Context, st *folderNav, tree *store.FolderTree, f *store.FolderNode, look navLook, nested, open bool, pad float32) (action func()) {
	p := a.P()
	active := a.Section == SecNotes && a.FolderID == f.ID
	id, parentOf := f.ID, f.Parent
	lead := func(bool) {
		if !nested {
			return
		}
		if len(f.Children) == 0 {
			ui.Box(c).Size(12, 16).Shrink(0).Margin(0, -4, 0, 0)
			return
		}
		tip := "折叠"
		if !open {
			tip = "展开"
		}
		caret := ui.ButtonBase(c).Size(12, 16).Shrink(0).Margin(0, -4, 0, 0).Radius(RadiusSm).Label(tip).Tooltip(tip)
		if caret.Hovered() {
			caret.Background(p.Hover)
		}
		caret.Children(func() {
			ic := ui.Icon(c, Icon("chevron-right")).Size(12, 12).TextColor(p.Text3)
			if a.Layout() == LayoutMac {
				macCaret(ic, open)
			} else if open {
				ic.Rotate(90)
			}
		})
		if caret.Clicked() {
			action = func() { a.setFolded(id, open) }
		}
	}
	trail := func(hovered bool) {
		plus := ui.ButtonBase(c).Size(20, 20).Shrink(0).Margin(0, -4, 0, 0).Radius(RadiusSm).
			Label("在「" + f.Name + "」新建笔记").Tooltip("在「" + f.Name + "」新建笔记")
		color := p.Text3
		if look.mac {
			color = p.Accent
		}
		if plus.Hovered() {
			plus.Background(p.Active)
			color = p.Text
		}
		if !hovered && !active {
			plus.Opacity(0)
		}
		plus.Children(func() { ui.Icon(c, Icon("plus")).Size(14, 14).TextColor(color) })
		if plus.Clicked() {
			action = func() { a.navNewNote(id) }
		}
	}
	r := a.navRow(c, look, "folder", f.Name, active, st.over == id, pad, lead, trail).Drag(folderDrag{id})
	if f.Depth > 0 {
		r.Tooltip(f.PathLabel())
	}
	a.dropTarget(c, st, r, tree, id, true, f, true, &id)
	r.PopoverMenu(func(m *ui.Menu) {
		if menuItem(m, "新建笔记", "square-pen").Chosen() {
			action = func() { a.navNewNote(id) }
		}
		if menuItem(m, "新建子文件夹", "folder-plus").Chosen() {
			action = func() { a.startAdding(st, id) }
		}
		if menuItem(m, "重命名", "pencil").Chosen() {
			action = func() { st.renaming, st.adding, st.draft = id, false, f.Name }
		}
		if parentOf != nil && menuItem(m, "移到顶层", "folder-up").Chosen() {
			action = func() { a.navMoveFolder(tree, id, nil) }
		}
		m.Separator()
		if menuItem(m, "删除文件夹", "trash-2").Danger().Chosen() {
			action = func() { st.deleting = f }
		}
	}, popMenu)
	switch {
	case r.DoubleClicked():
		action = func() { st.renaming, st.adding, st.draft = id, false, f.Name }
	case r.Clicked() && action == nil:
		action = func() { a.ShowNotes(id, "") }
	}
	return action
}

// dropTarget makes e take notes dropped on it (with notes: into folder f,
// or out of every folder for nil) and folders (with folders: under parent,
// nil for the top level, where the tree allows), tinted while one is over it.
func (a *App) dropTarget(c *ui.Context, st *folderNav, e ui.Element, tree *store.FolderTree, key string,
	notes bool, f *store.FolderNode, folders bool, parent *string) {
	// An element takes one type of value: notes, folders, or either.
	var v navDrop
	var ok bool
	switch {
	case notes && folders:
		v, ok = ui.DragOver[navDrop](e)
	case notes:
		v, ok = ui.DragOver[NoteDrag](e)
	default:
		v, ok = ui.DragOver[folderDrag](e)
	}
	over := false
	if ok {
		switch d := v.(type) {
		case NoteDrag:
			over = notes
		case folderDrag:
			over = folders && tree.CanMoveFolder(d.ID, parent)
		}
	}
	switch {
	case over && st.over != key:
		st.over, st.overSince = key, c.Now()
	case !over && st.over == key:
		st.over = ""
	}
	// Hovering a folded folder unfolds it, so a drop can reach inside.
	if over && parent != nil && slices.Contains(a.Prefs.FoldersCollapsed, *parent) {
		if wait := 600*time.Millisecond - c.Now().Sub(st.overSince); wait <= 0 {
			a.setFolded(*parent, false)
		} else {
			c.After(wait)
		}
	}
	var dropped navDrop
	switch {
	case notes && folders:
		dropped, ok = ui.Drop[navDrop](e)
	case notes:
		dropped, ok = ui.Drop[NoteDrag](e)
	default:
		dropped, ok = ui.Drop[folderDrag](e)
	}
	if !ok {
		return
	}
	st.over = ""
	switch d := dropped.(type) {
	case NoteDrag:
		a.navMoveNotes(c, d.IDs, f)
	case folderDrag:
		if tree.CanMoveFolder(d.ID, parent) {
			a.navMoveFolder(tree, d.ID, parent)
		}
	}
}

// folderInput names a new folder, or renames one: Enter or leaving it
// saves, Escape gives up.
func (a *App) folderInput(c *ui.Context, st *folderNav, indent float32, submit func(name string)) {
	p := a.P()
	done := func(save bool) {
		name := strings.TrimSpace(st.draft)
		st.adding, st.renaming, st.draft = false, "", ""
		if save && name != "" {
			submit(name)
		}
	}
	in := ui.TextInput(c, &st.draft).Placeholder("文件夹名称").AutoFocus().Height(Ctl).Shrink(0).
		Margin(0, 0, 0, max(0, indent-8)).Padding(0, 8).Radius(Radius).Border(1, p.Accent).Background(p.BgMain).FontSize(Fs)
	in.OnTextKey(func(k ui.TextKey) bool {
		if k.Key == ui.KeyEscape {
			st.draft = ""
			done(false)
			return true
		}
		return false
	})
	switch {
	case in.Submitted():
		done(true)
	case in.FocusLeft():
		done(true)
	}
}

// tagChips are the console's tags under the folders: each filters the
// notes, again to show them all.
func (a *App) tagChips(c *ui.Context) {
	tags := a.tags()
	if len(tags) == 0 {
		return
	}
	p := a.P()
	ui.Row(c).Wrap().Gap(4).Padding(8, 8, 0, 8).Children(func() {
		for _, t := range tags {
			on := a.Section == SecNotes && a.Tag == t.Tag
			b := ui.ButtonBase(c.Key("chip:"+t.Tag)).Height(20).MaxWidthPercent(100).Padding(0, 6).Radius(RadiusSm).
				Border(1, p.Border).Label("#" + t.Tag).Tooltip("#" + t.Tag)
			color := p.Text3
			switch {
			case on:
				b.BorderColor(p.AccentLine).Background(p.AccentSoft)
				color = p.Accent
			case b.Hovered():
				b.BorderColor(p.BorderStrong)
				color = p.Text
			}
			a.fadeHover(b)
			color = a.fadeColor(b, "fg", color)
			b.Children(func() { Txt(c, "#"+t.Tag, FsXs, color).SingleLine().MinWidth(0) })
			if b.Clicked() {
				if on {
					a.ShowNotes("", "")
				} else {
					a.ShowNotes("", t.Tag)
				}
			}
		}
	})
}

// navNewNote makes a note in a folder and opens it in a tab of its own, so
// what you were reading stays open.
func (a *App) navNewNote(folder string) {
	opts := store.NewNote{}
	if folder != "" {
		opts.FolderID = &folder
	}
	id, err := a.Store.CreateNote(opts)
	if err != nil {
		a.Toast("新建笔记失败")
		return
	}
	if a.Section != SecNotes || a.Tag != "" || a.FolderID != folder {
		a.ShowNotes(folder, "")
	}
	a.OpenNote(id, true)
}

// navMoveNotes puts notes into a folder (nil: out of every folder).
func (a *App) navMoveNotes(c *ui.Context, ids []string, f *store.FolderNode) {
	var to *string
	if f != nil {
		to = &f.ID
	}
	for _, id := range ids {
		if err := a.Store.MoveNote(id, to); err != nil {
			a.Toast("移动失败")
			return
		}
	}
	if f != nil {
		c.Toast("已移到「" + f.PathLabel() + "」")
	} else {
		c.Toast("已移出文件夹")
	}
}

// navTrashNotes moves notes to the trash, offering to undo it; their tabs close.
func (a *App) navTrashNotes(c *ui.Context, ids []string) {
	var done []string
	for _, id := range ids {
		if err := a.Store.TrashNote(id); err == nil {
			done = append(done, id)
		}
	}
	if len(done) == 0 {
		return
	}
	a.CloseTabsFor(func(t Tab) bool { return t.IsNote() && slices.Contains(done, t.ID) })
	a.Selected = slices.DeleteFunc(a.Selected, func(x string) bool { return slices.Contains(done, x) })
	msg := "已移到回收站"
	if len(done) > 1 {
		msg = fmt.Sprintf("%d 篇笔记已移到回收站", len(done))
	}
	c.ToastAction(msg, "撤销", func() {
		for _, id := range done {
			_ = a.Store.RestoreNote(id)
		}
	})
}

// navMoveFolder moves a folder under another (nil: top level).
func (a *App) navMoveFolder(tree *store.FolderTree, id string, parent *string) {
	moved, err := a.Store.MoveFolder(id, parent)
	if err != nil || !moved {
		return
	}
	if parent != nil {
		a.setFolded(*parent, false)
		if t := tree.ByID[*parent]; t != nil {
			a.Toast("已移到「" + t.PathLabel() + "」")
			return
		}
	}
	a.Toast("已移到顶层")
}

// deleteFolderText asks before a folder goes, saying what goes with it.
func deleteFolderText(tree *store.FolderTree, f *store.FolderNode) string {
	ids := tree.SubtreeIDs(f.ID)
	var notes int64
	for _, id := range ids {
		if n := tree.ByID[id]; n != nil {
			notes += n.Count
		}
	}
	var parts []string
	if len(ids) > 1 {
		parts = append(parts, fmt.Sprintf("%d 个子文件夹", len(ids)-1))
	}
	if notes > 0 {
		parts = append(parts, fmt.Sprintf("%d 篇笔记（移到回收站）", notes))
	}
	what := ""
	if len(parts) > 0 {
		what = "，连同其中的" + strings.Join(parts, "和")
	}
	return "删除文件夹「" + f.Name + "」" + what + "？"
}

func init() {
	// The question before a folder is deleted, over the window.
	registerOverlay(40, func(a *App, c *ui.Context) {
		st := Local(a, "folder-nav", func() *folderNav { return &folderNav{} })
		if st.deleting == nil || a.Store == nil {
			return
		}
		f := st.deleting
		tree := a.folderTree()
		open := true
		a.Dialog(c, &open, "删除文件夹", 380, func() {
			Txt(c, deleteFolderText(tree, f), Fs, a.P().Text2).Wrap()
		}, func() {
			if a.Btn(c, "取消", "").Clicked() {
				open = false
			}
			if a.DangerBtn(c, "删除").Clicked() {
				open = false
				ids := tree.SubtreeIDs(f.ID)
				if err := a.Store.DeleteFolder(f.ID); err != nil {
					a.Toast("删除失败")
				} else if a.FolderID != "" && slices.Contains(ids, a.FolderID) {
					parent := ""
					if f.Parent != nil {
						parent = *f.Parent
					}
					a.ShowNotes(parent, "")
				}
			}
		})
		if !open {
			st.deleting = nil
		}
	})
}

// menuItem is a menu's item with a lucide icon, the icon made once.
var menuIcons = map[string]ui.MenuIcon{}

func menuItem(m *ui.Menu, label, icon string) *ui.MenuItem {
	it := m.Item(label)
	mi, ok := menuIcons[icon]
	if !ok {
		if made, err := mygo.NewMenuIconSVG(Icon(icon), true); err == nil {
			mi = made
		}
		menuIcons[icon] = mi
	}
	if mi != nil {
		it.Icon(mi)
	}
	return it
}
