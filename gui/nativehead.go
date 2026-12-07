package gui

import (
	"strconv"
	"strings"
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// The native editor's heading: the row of buttons at the top right of the
// pane, a note's line of folder, time, length and tags under its title, and
// a journal day's date. Page.tsx's doc-actions, doc-meta and journal-head.

// nativeActions is the row of small buttons at the pane's top right: in the
// console the width, then pin, the globe of a note shared, more, and the
// split's close.
func (a *App) nativeActions(c *ui.Context, pane string, nd *nativeDoc, note *store.Note) {
	primary := pane == "main"
	exists := nd.id != "" && note != nil
	if nd.journal && !exists && primary {
		return
	}
	shared := false
	if exists {
		sh := Load(a, "share:"+nd.id, func() (*store.Share, error) { return a.Store.GetShare(nd.id) })
		shared = sh != nil && sh.Public != 0
	}
	row := ui.Row(c.Key("native-actions-" + pane)).Absolute().Top(8).Right(8).Gap(2).AlignItems(ui.Center)
	row.Children(func() {
		if !nd.journal && exists {
			// The other layouts keep the width in their toolbar.
			if a.Layout() == LayoutConsole {
				icon, tip := "unfold-horizontal", "宽版"
				if a.WideDoc {
					icon, tip = "arrows-to-axis-dashed-vertical", "窄版" // lucide's fold-horizontal
				}
				if a.IconBtn(c.Key("wide"), icon, tip, CtlSm).Clicked() {
					a.WideDoc = !a.WideDoc
				}
				tip = "显示目录"
				if a.Outline {
					tip = "隐藏目录"
				}
				if a.IconBtnOn(c.Key("outline"), "table-of-contents", tip, CtlSm, a.Outline).Clicked() {
					a.Outline = !a.Outline
				}
			}
			pinned := note.Pinned != 0
			tip := "置顶"
			if pinned {
				tip = "取消置顶"
			}
			if a.IconBtnOn(c.Key("pin"), "pin", tip, CtlSm, pinned).Clicked() {
				_ = a.Store.SetNotePinned(nd.id, !pinned)
				a.Rev++
			}
		}
		if shared {
			if a.IconBtnOn(c.Key("shared"), "globe", "已公开为网页（点击管理）", CtlSm, true).Clicked() {
				a.nativeShare(nd)
			}
		}
		if exists {
			a.IconBtn(c.Key("more"), "ellipsis", "更多", CtlSm).Menu(func(m *ui.Menu) {
				a.nativeMore(c, m, pane, nd, shared)
			})
		}
		if !primary {
			if a.IconBtn(c.Key("close"), "x", "关闭分屏  ⌥⌘\\", CtlSm).Clicked() {
				a.OpenSplit(nil)
			}
		}
	})
}

// nativeMore is the more menu: share, copy as Markdown (a note), open on
// the right (the main pane), trash.
func (a *App) nativeMore(c *ui.Context, m *ui.Menu, pane string, nd *nativeDoc, shared bool) {
	split := func() {
		if pane != "main" {
			return
		}
		if nlIcon(m.Item("在右侧打开").ID("split"), "columns-2").Chosen() {
			t := NoteTab(nd.id)
			if nd.journal {
				t = JournalTab(nd.date)
			}
			a.OpenSplit(&t)
		}
	}
	if nd.journal {
		split()
		if pane == "main" {
			m.Separator()
		}
	}
	shareLabel := "分享为网页…"
	if shared {
		shareLabel = "分享设置…"
	}
	if nlIcon(m.Item(shareLabel).ID("share"), "globe").Chosen() {
		a.nativeShare(nd)
	}
	if !nd.journal {
		if nlIcon(m.Item("复制为 Markdown").ID("markdown"), "copy").Chosen() {
			md := nd.rt.Text().Markdown()
			if t := strings.TrimSpace(nd.title); t != "" {
				md = "# " + t + "\n\n" + md
			}
			c.WriteClipboard(md)
			a.Toast("已复制为 Markdown")
		}
		split()
	}
	// What only the page edits, as a table, a video or a picture's size.
	if nlIcon(m.Item("在网页编辑器中编辑").ID("page"), "app-window").Chosen() {
		a.toPage(nd)
	}
	m.Separator()
	if nlIcon(m.Item("移到回收站").ID("trash").Danger(), "trash-2").Chosen() {
		a.saveNative(nd)
		if nd.journal {
			jlTrash(a, c, nd.id)
		} else {
			nd.trashed = true // on purpose, not left empty
			nlTrash(a, c, []string{nd.id}, "")
		}
	}
}

// nativeShare saves what is pending, for the page shared to hold it, and
// opens the share dialog.
func (a *App) nativeShare(nd *nativeDoc) {
	a.saveNative(nd)
	if nd.id != "" {
		a.ShareNoteID = nd.id
	}
}

// nativeMeta is a note's line under its title: its folder, which moves it,
// when it was edited, its length and its tags.
func (a *App) nativeMeta(c *ui.Context, nd *nativeDoc, note *store.Note) {
	p := a.P()
	tree := Load(a, "folders", a.Store.ListFolders)
	label := "未归档"
	var in *store.FolderNode
	if note.FolderID != nil && tree != nil {
		if in = tree.ByID[*note.FolderID]; in != nil {
			label = in.PathLabel()
		}
	}
	ui.Row(c.Key("meta")).Wrap().GapX(12).GapY(4).AlignItems(ui.Center).Children(func() {
		b := ui.ButtonBase(c.Key("folder")).Height(20).Padding(0, 4).Margin(0, 0, 0, -4).Gap(4).Radius(RadiusSm).
			AlignItems(ui.Center).Shrink(1).MinWidth(0).Label("移动到文件夹").Tooltip("移动到文件夹")
		a.fadeHover(b)
		color := p.Text3
		if b.Hovered() {
			color = p.Text
			b.Background(p.Hover)
		}
		color = a.fadeColor(b, "fg", color)
		b.Children(func() {
			ui.Icon(c, Icon("folder")).Size(12, 12).TextColor(color).Shrink(0)
			Txt(c, label, FsSm, color).MaxLines(1).Ellipsis("…").Shrink(1).MinWidth(0)
			ui.Icon(c, Icon("chevron-down")).Size(11, 11).TextColor(color).Shrink(0)
		})
		b.Menu(func(m *ui.Menu) {
			if tree != nil {
				for _, f := range tree.Flat {
					it := nlIcon(m.Item(nlIndent(f.Depth)+f.Name).ID("f:"+f.ID), "folder")
					if in != nil && in.ID == f.ID {
						it.Trailing("当前")
					}
					if it.Chosen() {
						(&notesSection{a: a}).move([]string{nd.id}, f)
					}
				}
				if len(tree.Flat) > 0 {
					m.Separator()
				}
			}
			if m.Item("不放入文件夹").ID("none").Chosen() {
				(&notesSection{a: a}).move([]string{nd.id}, nil)
			}
		})
		Txt(c, "编辑于 "+relTime(note.UpdatedAt), FsSm, p.Text3).NoWrap().FontFeatures("tnum")
		Txt(c, strconv.Itoa(nd.words)+" 字", FsSm, p.Text3).NoWrap().FontFeatures("tnum")
		if tags := strings.Fields(note.Tags); len(tags) > 0 {
			ui.Row(c).Wrap().Gap(4).MinWidth(0).Children(func() {
				for _, t := range tags {
					ui.Box(c).Height(20).Padding(0, 6).Radius(RadiusSm).Background(p.AccentSoft).AlignItems(ui.Center).Children(func() {
						Txt(c, "#"+t, FsSm, p.Accent).MaxLines(1).Ellipsis("…").MaxWidth(14 * FsSm)
					})
				}
			})
		}
	})
}

// nativeDayHead is a journal day's heading: 11月30日, then 周一 · 2026年,
// and 今天 in the accent on today.
func (a *App) nativeDayHead(c *ui.Context, date string) {
	p := a.P()
	day, err := time.Parse("2006-01-02", date)
	if err != nil {
		Txt(c, date, FsH1, p.Text).FontWeight(600)
		return
	}
	wd := []string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}[day.Weekday()]
	ui.Row(c).Wrap().GapX(12).GapY(4).AlignItems(ui.Baseline).Children(func() {
		Txt(c, day.Format("1月2日"), FsH1, p.Text).FontWeight(600).FontFeatures("tnum")
		// A text's trailing space is dropped: the gap stands for the spaces
		// around the dot before 今天.
		ui.Row(c).Gap(4).AlignItems(ui.Baseline).Children(func() {
			Txt(c, wd+" · "+day.Format("2006年"), Fs, p.Text3)
			if date == today() {
				Txt(c, "·", Fs, p.Text3)
				Txt(c, "今天", Fs, p.Accent).FontWeight(500)
			}
		})
	})
}
