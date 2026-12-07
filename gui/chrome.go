package gui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// The window's chrome: the console's title bar (TitleBar.tsx), rail
// (Rail.tsx) and status bar (StatusBar.tsx), the macOS layouts' source list
// (MacSidebar.tsx) and bars (MacBars.tsx). The tab strip is in
// chrome_tabs.go, focus mode's edges and the toasts in chrome_overlay.go.

// ---------- Shared pieces ----------

// macTone are the source list's neutral fills (mac.css --mac-*), which the
// palette does not carry: hover, selection, search field and separator.
type macTone struct{ Hover, Sel, Field, Sep ui.Color }

func (a *App) macTone() macTone {
	if a.P().Dark {
		return macTone{ui.RGBA(255, 255, 255, 0.05), ui.RGBA(255, 255, 255, 0.1), ui.RGBA(255, 255, 255, 0.07), ui.RGBA(255, 255, 255, 0.07)}
	}
	return macTone{ui.RGBA(0, 0, 0, 0.045), ui.RGBA(0, 0, 0, 0.085), ui.RGBA(0, 0, 0, 0.055), ui.RGBA(0, 0, 0, 0.08)}
}

// btnShape is an icon button's box and glyph.
type btnShape struct{ W, H, R, Glyph float32 }

var (
	shapeSm      = btnShape{CtlSm, CtlSm, Radius, 15} // .icon-btn.sm
	shapeCapsule = btnShape{30, 26, 13, 15}           // 液态玻璃's .capsule .icon-btn
)

// toolBtn is .icon-btn: Text3 until hovered, the accent when on.
func (a *App) toolBtn(c *ui.Context, icon, tip string, s btnShape, on bool) ui.Element {
	p := a.P()
	b := ui.ButtonBase(c).Size(s.W, s.H).Shrink(0).Radius(s.R).Label(tip)
	if tip != "" {
		b.Tooltip(tip)
	}
	a.macFade(b)
	color := p.Text3
	if b.Hovered() {
		b.Background(p.Hover)
		color = p.Text
	}
	if b.Pressed() {
		b.Background(p.Active)
	}
	if on {
		color = p.Accent
	}
	a.fadeHover(b)
	color = a.fadeColor(b, "fg", color)
	glyph := s.Glyph
	if icon == "maximize-2" {
		glyph-- // the focus button's symbol reads larger: 14 beside 15
	}
	b.Children(func() { ui.Icon(c, Icon(icon)).Size(glyph, glyph).TextColor(color) })
	return b
}

// quietKbd is the ⌘K inside the search fields: a label, not a key cap.
func (a *App) quietKbd(c *ui.Context, keys string) ui.Element {
	return Mono(Txt(c, keys, FsXs, a.P().Text4)).NoWrap()
}

// insetLeft is the room the traffic lights take, as
// var(--mygo-titlebar-inset-left, fallback).
func insetLeft(c *ui.Context, fallback float32) float32 {
	if l := c.TitleBar().Left; l > 0 {
		return l
	}
	return fallback
}

var sectionLabel = map[Section]string{SecJournal: "日记", SecNotes: "笔记", SecTodos: "待办", SecLedger: "记账", SecTrash: "回收站"}
var todoLabel = map[TodoFilter]string{"today": "今天", "upcoming": "计划", "all": "全部", "done": "已完成", "notes": "笔记中"}

// folderTree is every folder, an empty tree without a store.
func (a *App) folderTree() *store.FolderTree {
	if a.Store == nil {
		return store.EmptyTree()
	}
	t := Load(a, "folders", a.Store.ListFolders)
	if t == nil {
		return store.EmptyTree()
	}
	return t
}

func (a *App) counts() store.Counts {
	if a.Store == nil {
		return store.Counts{}
	}
	return Load(a, "counts", a.Store.Counts)
}

func (a *App) tags() []store.TagCount {
	if a.Store == nil {
		return nil
	}
	return Load(a, "tags", a.Store.ListTags)
}

// Crumbs say where you are: the module, then its folder, filter or month.
func (a *App) Crumbs() []string {
	out := []string{sectionLabel[a.Section]}
	switch a.Section {
	case SecNotes:
		switch f := a.folderTree().ByID[a.FolderID]; {
		case a.Tag != "":
			out = append(out, "#"+a.Tag)
		case a.FolderID != "" && f != nil:
			out = append(out, f.PathLabel())
		default:
			out = append(out, "全部笔记")
		}
	case SecTodos:
		if l, ok := todoLabel[a.TodoFilter]; ok {
			out = append(out, l)
		}
	case SecLedger:
		out = append(out, store.MonthLabel(a.LedgerMonth))
	}
	return out
}

// crumbs draws them: "/" between, the last one brighter. strong is 邮件's
// toolbar, where they read as its title.
func (a *App) crumbs(c *ui.Context, strong bool) {
	p := a.P()
	size := float32(FsSm)
	if strong {
		size = Fs
	}
	list := a.Crumbs()
	ui.Row(c).MinWidth(0).Shrink(1).AlignItems(ui.Center).Children(func() {
		for i, s := range list {
			if i > 0 {
				Txt(c, "/", size, p.Text4).Margin(0, 6).NoWrap()
			}
			t := Txt(c.Key(i), s, size, p.Text3).SingleLine().MinWidth(0)
			if a.consoleMotion() {
				// Where you are changes with a short crossfade.
				t.ContentTransition(ui.ContentTransition{})
			}
			if i == len(list)-1 {
				t.TextColor(p.Text2)
				if strong {
					t.TextColor(p.Text).FontWeight(600)
				}
			}
		}
	})
}

// themeNext cycles the appearance as the rail's button does.
var themeNext = map[string]string{"system": "light", "light": "dark", "dark": "system"}
var themeIcon = map[string]string{"system": "monitor", "light": "sun", "dark": "moon"}
var themeLabel = map[string]string{"system": "跟随系统", "light": "浅色", "dark": "深色"}

func (a *App) cycleTheme() {
	next := themeNext[a.Prefs.Theme]
	a.SetPrefs(func(p *Prefs) { p.Theme = next })
}

// envChip says which copy of the app this is, read off its data folder:
// 开发版 for the dev app, 测试 · <profile> for a test profile, none for the
// release app.
func (a *App) envChip(c *ui.Context) {
	base := filepath.Base(a.Svc.DataDir)
	const name = "Daily Notebook"
	var label string
	profile := false
	switch {
	case base == name+" Dev":
		label = "开发版"
	case strings.HasPrefix(base, name+" "):
		label, profile = "测试 · "+strings.TrimPrefix(base, name+" "), true
	default:
		return
	}
	p := a.P()
	color := p.Amber
	if profile {
		color = p.Accent
	}
	Txt(c, label, FsXs, color).FontWeight(500).FixedLineHeight(16).Padding(1, 6).Radius(RadiusSm).
		Background(color.Alpha(0.14)).NoWrap().Shrink(0).Tooltip("数据目录：" + a.Svc.DataDir)
}

// ---------- Sync and updates ----------

// syncLook is what the sync button shows for the sync state.
func (a *App) syncLook() (icon, text, tip string, status string) {
	icon, text, tip = "cloud-off", "未开启同步", "同步设置  ·  立即同步  ⌥⌘S"
	if a.Sync == nil {
		return icon, text, tip, "off"
	}
	s := a.Sync.State()
	switch s.Status {
	case "unavailable":
		text, tip = "浏览器预览", "数据只存在这个浏览器的 localStorage 里"
	case "idle":
		icon, text = "cloud", "已开启同步"
		if s.LastSyncAt > 0 {
			text = "已同步 · " + store.RelativeTime(s.LastSyncAt)
		}
	case "syncing":
		icon, text = "refresh-cw", "同步中…"
		if s.Total > 0 {
			text = fmt.Sprintf("同步中 %d/%d", s.Done, s.Total)
		}
	case "error":
		icon, text, tip = "circle-exclamation-point", "同步失败", s.Error
	}
	return icon, text, tip, s.Status
}

// syncStatus is the sync button: the status bar's, or the source list's
// footer (mac). A click syncs now, or opens the sync settings while sync
// is not set up.
func (a *App) syncStatus(c *ui.Context, mac bool) ui.Element {
	p := a.P()
	icon, text, tip, status := a.syncLook()
	b := ui.ButtonBase(c).Shrink(1).MinWidth(0).Radius(RadiusSm).Label(text).Justify(ui.Start)
	if tip != "" {
		b.Tooltip(tip)
	}
	size := float32(FsXs)
	if mac {
		b.Height(CtlSm).Padding(0, 8).Gap(8).Radius(Radius)
		size = FsSm
	} else {
		b.Height(18).Padding(0, 4).Margin(0, 0, 0, -4).Gap(4)
	}
	color := p.Text3
	if b.Hovered() {
		color = p.Text
		if mac {
			b.Background(a.macTone().Hover)
		} else {
			b.Background(p.Hover)
		}
	}
	if status == "error" {
		color = p.Red
	}
	// The source list keeps its symbols in a 16px column, as its rows do.
	b.Children(func() {
		ui.Row(c).Width(map[bool]float32{true: 16, false: 12}[mac]).Shrink(0).Justify(ui.Center).Children(func() {
			ic := ui.Icon(c, Icon(icon)).Size(12, 12).TextColor(color)
			if status == "syncing" {
				ic.Rotate(ic.Loop("spin", time.Second, ui.Linear) * 360)
			}
		})
		Txt(c, text, size, color).SingleLine().MinWidth(0).FontFeatures("tnum")
	})
	if b.Clicked() {
		if a.Sync == nil || status == "off" || status == "unavailable" {
			a.Settings = "sync"
		} else {
			a.Sync.SyncNow()
		}
	}
	// "x 分钟前" stays current.
	c.After(time.Minute)
	return b
}

// updateState is the update service's state, when there is one.
func (a *App) updateState() (UpdateInfo, bool) {
	api := a.updatesAPI()
	if api == nil {
		return UpdateInfo{}, false
	}
	return api.State(), true
}

// updateBadge shows only while a newer version waits: found, downloading or ready.
func (a *App) updateBadge(c *ui.Context, mac bool) {
	u, ok := a.updateState()
	if !ok {
		return
	}
	if u.Status == "downloading" {
		c.After(time.Second)
	} else {
		c.After(30 * time.Second)
	}
	var text string
	switch u.Status {
	case "ready":
		text = "重启以更新到 " + u.Version
	case "downloading":
		pct := int64(0)
		if u.Total > 0 {
			pct = u.Downloaded * 100 / u.Total
		}
		text = fmt.Sprintf("下载更新 %d%%", pct)
	case "available":
		text = "新版本 " + u.Version
	}
	if u.Version == "" || text == "" {
		return
	}
	p := a.P()
	b := ui.ButtonBase(c).Radius(RadiusSm).Gap(4).Label(text).Tooltip("版本与更新")
	size := float32(FsXs)
	color := p.Text3
	if mac {
		b.Height(CtlSm).Padding(0, 8).Gap(8).Radius(Radius)
		size, color = FsSm, p.Accent
	} else {
		b.Height(18).Padding(0, 4)
	}
	if b.Hovered() {
		b.Background(p.Hover)
		if !mac {
			color = p.Text
		}
	}
	b.Children(func() {
		ui.Icon(c, Icon("circle-arrow-up")).Size(12, 12).TextColor(color)
		Txt(c, text, size, color).NoWrap().FontFeatures("tnum")
	})
	if b.Clicked() {
		a.Settings = "update"
	}
}

// docStateText is the document's word count and save state.
func (a *App) docStateText() string {
	if a.Doc == nil {
		return ""
	}
	state := "已保存"
	if a.Doc.Saving {
		state = "保存中…"
	}
	return fmt.Sprintf("%d 字 · %s", a.Doc.Words, state)
}

// ---------- Console: title bar, rail, status bar ----------

// titleBar is the console's 36px strip: it clears the traffic lights, says
// where you are and holds the command bar, centered on the window. Empty
// stretches drag the window.
func (a *App) titleBar(c *ui.Context) {
	p := a.P()
	w, _ := c.Size()
	doc := isDocSection(a.Section)
	left := insetLeft(c, 4) + 8
	// The command bar sits on the window's center line; what is left of it
	// truncates before reaching it.
	tw := min(440, max(240, w*0.36))
	room := (w-tw)/2 - left - 12
	bar := ui.Row(c.Key("titlebar")).Height(a.Layout().Titlebar()).Shrink(0).Padding(0, c.TitleBar().Right+8, 0, left).Gap(8).AlignItems(ui.Center).
		Background(p.BgRail).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).DragWindow()
	bar.Children(func() {
		ui.Row(c).MaxWidth(max(0, room)).MinWidth(0).Shrink(1).Gap(8).AlignItems(ui.Center).Children(func() {
			if a.toolBtn(c, "panel-left", "显示/隐藏列表  ⌘\\", shapeSm, false).Clicked() {
				a.PanelCollapsed = !a.PanelCollapsed
			}
			a.crumbs(c, false)
			a.envChip(c)
		})
		ui.Spacer(c)
		trig := ui.ButtonBase(c.Key("cmdbar")).Absolute().Left((w-tw)/2).Top((a.Layout().Titlebar()-CtlSm)/2).Width(tw).Height(CtlSm).
			Padding(0, 4, 0, 8).Gap(8).Radius(Radius).Border(1, p.Border).Background(p.BgMain).Label("搜索或输入 > 执行命令").Tooltip("搜索与命令  ⌘K")
		trig.Transition(hoverFade)
		color := p.Text3
		switch {
		case trig.Pressed():
			trig.BorderColor(p.BorderStrong).Background(mix(p.BgMain, p.Text, 0.97))
			color = p.Text2
		case trig.Hovered():
			trig.BorderColor(p.BorderStrong)
			color = p.Text2
		}
		color = trig.AnimateColor("fg", color, animHover)
		trig.Children(func() {
			ui.Icon(c, Icon("search")).Size(13, 13).TextColor(color)
			Txt(c, "搜索或输入 > 执行命令", FsSm, color).SingleLine().Grow(1).MinWidth(0)
			a.quietKbd(c, "⌘K").Margin(0, 4, 0, 0)
		})
		if trig.Clicked() {
			a.SetSearchOpen(true, "", "")
		}
		if doc {
			ui.Row(c).Gap(2).AlignItems(ui.Center).Children(func() { a.splitFocusBtns(c, shapeSm) })
		}
	})
}

// splitFocusBtns are the documents' split and focus buttons.
func (a *App) splitFocusBtns(c *ui.Context, s btnShape) {
	if a.toolBtn(c, "columns-2", "分屏  ⌥⌘\\（列表里 ⌥ 点击在右侧打开）", s, a.Split != nil).Clicked() {
		if a.Split != nil {
			a.OpenSplit(nil)
		} else {
			a.SetSearchOpen(true, "", "split")
		}
	}
	if a.toolBtn(c, "maximize-2", "专注模式  ⌘.", s, false).Clicked() {
		a.SetFocus(true)
	}
}

// railModules are the rail's modules; notes are a book in the rail.
var railModules = []struct {
	Sec         Section
	Label, Icon string
	Keys        string
}{
	{SecJournal, "日记", "calendar-days", "G D"},
	{SecNotes, "笔记", "book-open", "G N"},
	{SecTodos, "待办", "circle-check", "G T"},
	{SecLedger, "记账", "wallet", "G L"},
}

// railBtn is .rail-btn: a 32px tile, tinted with the accent when on. The
// tint of the module shown is one tile that slides from module to module.
func (a *App) railBtn(c *ui.Context, icon, label, tip string, glyph float32, on bool) ui.Element {
	return a.railBtnSel(c, icon, label, tip, glyph, on, on)
}

// railBtnSel is a railBtn whose tint is the sliding module tile (slide) or
// its own (on without slide: settings, over whatever module is shown).
func (a *App) railBtnSel(c *ui.Context, icon, label, tip string, glyph float32, on, slide bool) ui.Element {
	p := a.P()
	b := ui.ButtonBase(c).Size(32, 32).Shrink(0).Radius(Radius).Label(label).Tooltip(tip).Transition(hoverFade)
	color := p.Text3
	switch {
	case on:
		color = p.Accent
		if !slide {
			b.Background(p.AccentSoft)
		}
	case b.Pressed():
		b.Background(p.Active)
		color = p.Text
	case b.Hovered():
		b.Background(p.Hover)
		color = p.Text
	}
	color = b.AnimateColor("fg", color, animHover)
	b.Children(func() {
		if on && slide {
			b.ZIndex(-1) // the tile passes under the other buttons' glyphs
			ui.Box(c.Key("rail-tile")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Radius(Radius).Background(p.AccentSoft).PassThrough().ZIndex(-1).
				Transition(ui.ElementTransition{Animation: &animSlide, Position: true, Size: true, Match: railTile{}})
		}
		ui.Icon(c, Icon(icon)).Size(glyph, glyph).TextColor(color)
	})
	return b
}

// railTile is the identity of the rail's sliding tint.
type railTile struct{}

// rail is the console's 44px strip of module icons on the far left.
func (a *App) rail(c *ui.Context) {
	p := a.P()
	n := a.counts()
	// 1 DIP at the top centers the first tile on the column headers' line
	// (TabsH 34 against a 32 tile).
	ui.Column(c.Key("rail")).Width(RailW).Shrink(0).Padding(1, 0, 8, 0).Gap(4).AlignItems(ui.Center).Background(p.BgRail).
		BorderWidth(0, 1, 0, 0).BorderColor(p.Border).Children(func() {
		for _, m := range railModules {
			b := a.railBtn(c.Key(m.Sec), m.Icon, m.Label, m.Label+"  "+m.Keys, 18, a.Section == m.Sec)
			if m.Sec == SecTodos && n.Todos > 0 {
				b.Children(func() {
					Mono(Txt(c, fmt.Sprint(n.Todos), 9, p.AccentText)).FontWeight(600).FixedLineHeight(14).TextAlign(ui.Center).
						Absolute().Right(1).Top(2).MinWidth(14).Height(14).Padding(0, 3).Radius(7).Background(p.Accent).PassThrough().
						ContentTransition(ui.ContentTransition{Numeric: true})
				})
			}
			if b.Clicked() {
				if m.Sec == SecNotes {
					a.ShowNotes(a.FolderID, a.Tag)
				} else {
					a.Go(m.Sec)
				}
			}
		}
		ui.Spacer(c)
		if a.railBtn(c.Key("search"), "search", "搜索", "搜索与命令  ⌘K", 17, false).Clicked() {
			a.SetSearchOpen(true, "", "")
		}
		trash := a.railBtn(c.Key("trash"), "trash-2", "回收站", "回收站  G R（可把笔记拖到这里）", 17, a.Section == SecTrash)
		a.trashDrop(c, trash, false)
		if trash.Clicked() {
			a.Go(SecTrash)
		}
		theme := a.railBtn(c.Key("theme"), themeIcon[a.Prefs.Theme], "切换外观", "外观："+themeLabel[a.Prefs.Theme]+"  ⌘⇧D", 17, false)
		if theme.Clicked() {
			a.cycleTheme()
		}
		if a.railBtnSel(c.Key("settings"), "settings", "设置", "设置  ⌘,", 17, a.Settings != "", false).Clicked() {
			a.Settings = "general"
		}
	})
}

// trashDrop makes e take notes dragged from the list, to the trash: tinted
// red while one is over it.
func (a *App) trashDrop(c *ui.Context, e ui.Element, mac bool) {
	p := a.P()
	if _, over := ui.DragOver[NoteDrag](e); over {
		e.Background(p.Red.Alpha(0.14))
		if mac {
			e.InsetShadow(0, 0, 0, 1, p.Red)
		}
	}
	if d, ok := ui.Drop[NoteDrag](e); ok {
		a.navTrashNotes(c, d.IDs)
	}
}

// statusBar is the console's 24px strip along the bottom: state only (sync,
// the document's count and save, updates).
func (a *App) statusBar(c *ui.Context) {
	p := a.P()
	ui.Row(c.Key("statusbar")).Height(StatusH).Shrink(0).Padding(0, 12).Gap(16).AlignItems(ui.Center).ClipX().
		Background(p.BgRail).BorderWidth(1, 0, 0, 0).BorderColor(p.Border).Children(func() {
		a.syncStatus(c, false)
		if isDocSection(a.Section) && a.Doc != nil {
			Txt(c, a.docStateText(), FsXs, p.Text3).NoWrap().FontFeatures("tnum")
		}
		ui.Spacer(c)
		a.updateBadge(c, false)
	})
}

// ---------- The macOS layouts' source list ----------

// navLook is how a source-list row looks: the console's folder tree, or a
// macOS source list.
type navLook struct {
	mac bool
	h   float32
	// muted labels in Text3, as an offer rather than a place (新建文件夹).
	muted bool
}

func (a *App) navLookHere() navLook {
	if a.Layout().Mac() {
		return navLook{mac: true, h: Ctl}
	}
	return navLook{h: 26}
}

// navRow is .nav-item: an icon, a label, then what trail builds. drop
// tints it as a drop target.
func (a *App) navRow(c *ui.Context, look navLook, icon, label string, active, drop bool, pad float32, lead, trail func(hovered bool)) ui.Element {
	if a.Layout() == LayoutMac {
		return a.macNavRow(c, look, icon, label, active, drop, pad, lead, trail) // layout_mac.go
	}
	p := a.P()
	glass := a.Layout() == LayoutGlass
	r := ui.ButtonBase(c).FillWidth().Height(look.h).Shrink(0).Padding(0, 8, 0, pad).Gap(8).Radius(Radius).Justify(ui.Start).Label(label)
	if glass {
		r.Radius(RadiusLg)
	}
	hovered := r.Hovered()
	color, iconColor := p.Text2, p.Text3
	if look.mac {
		color, iconColor = p.Text, p.Accent
		if !c.WindowActive() {
			iconColor = p.Text3
		}
	}
	if look.muted {
		color = p.Text3
	}
	weight := 400
	switch {
	case drop:
		r.Background(p.AccentSoft).InsetShadow(0, 0, 0, 1, p.Accent)
		color, iconColor = p.Accent, p.Accent
	case active && look.mac && glass:
		r.Background(p.GlassSel)
		color, weight = p.Text, 500
	case active && look.mac:
		r.Background(a.macTone().Sel)
		color, weight = p.Text, 500
	case active && a.consoleMotion():
		color, iconColor, weight = p.Text, p.Accent, 500
	case active:
		r.Background(p.Selected)
		color, iconColor, weight = p.Text, p.Accent, 500
	case hovered && look.mac:
		r.Background(a.macTone().Hover)
	case hovered:
		r.Background(p.Hover)
		color = p.Text
	}
	a.fadeHover(r)
	color, iconColor = a.fadeColor(r, "fg", color), a.fadeColor(r, "icon", iconColor)
	r.Children(func() {
		if active && !drop && a.consoleMotion() {
			a.navTile(c, r, "nav")
		}
		if lead != nil {
			lead(hovered)
		}
		if icon != "" {
			ui.Icon(c, Icon(icon)).Size(16, 16).Shrink(0).TextColor(iconColor)
		}
		Txt(c, label, Fs, color).FontWeight(weight).SingleLine().Grow(1).MinWidth(0)
		if trail != nil {
			trail(hovered)
		}
	})
	return r
}

// navCount is a row's count, right-aligned.
func (a *App) navCount(c *ui.Context, n int64) {
	if n > 0 {
		Txt(c, fmt.Sprint(n), FsSm, a.P().Text3).FontFeatures("tnum").Shrink(0)
	}
}

// navGroupHeader is a section header of a source list (文件夹, 标签).
func (a *App) navGroupHeader(c *ui.Context, label string, mt float32) ui.Element {
	return ui.Row(c).Height(CtlSm).Shrink(0).Margin(mt, 0, 0, 0).Padding(0, 4, 0, 8).AlignItems(ui.Center).Radius(Radius).Children(func() {
		Txt(c, label, FsSm, a.P().Text3).FontWeight(500).Grow(1).NoWrap()
	})
}

// macModules are the source list's modules but notes, whose entry is the
// folder list's 全部笔记.
var macModules = []struct {
	Sec         Section
	Label, Icon string
	Keys        string
}{
	{SecJournal, "日记", "calendar-days", "G D"},
	{SecTodos, "待办", "circle-check", "G T"},
	{SecLedger, "记账", "wallet", "G L"},
}

// searchBox is the source list's search (mac-search) and the toolbars'
// search field: a field-like button opening the palette.
func (a *App) searchBox(c *ui.Context, label string, width float32) ui.Element {
	p := a.P()
	b := ui.ButtonBase(c).Height(Ctl).Shrink(0).Padding(0, 8).Gap(6).Radius(Radius).Background(a.macTone().Field).
		Label(label).Tooltip("搜索或输入 > 执行命令").Justify(ui.Start)
	if width > 0 {
		b.Width(width)
	}
	if a.Layout() == LayoutGlass {
		b.Radius(14)
	}
	color := p.Text3
	if b.Hovered() {
		color = p.Text2
	}
	b.Children(func() {
		ui.Icon(c, Icon("search")).Size(14, 14).TextColor(color)
		Txt(c, label, Fs, color).SingleLine().Grow(1).MinWidth(0)
		a.quietKbd(c, "⌘K")
	})
	if b.Clicked() {
		a.SetSearchOpen(true, "", "")
	}
	return b
}

// macSidebar is the macOS layouts' source list, under the traffic lights and
// over the window's sidebar material: what the console splits between its
// rail, its title bar, the notes panel's folders and the status bar. width 0
// fills its parent (液态玻璃's card).
func (a *App) macSidebar(c *ui.Context, width float32) {
	if a.Layout() == LayoutMac {
		a.macSourceList(c, width) // layout_mac.go
		return
	}
	p := a.P()
	layout := a.Layout()
	glass := layout == LayoutGlass
	side := ui.Column(c).AlignItems(ui.Stretch).MinHeight(0)
	if width > 0 {
		side.Width(width).Shrink(0).BorderWidth(0, 1, 0, 0).BorderColor(p.Border)
		// The window's material shows through; without it, the look it stands for.
		if !c.Vibrancy() {
			bg := ui.Hex("#e9e9ec")
			if p.Dark {
				bg = ui.Hex("#222225")
			}
			side.Background(bg)
		}
	} else {
		side.Grow(1)
	}
	look := navLook{mac: true, h: Ctl}
	n := a.counts()
	side.Children(func() {
		top, inset := layout.Titlebar(), insetLeft(c, 0)+8
		if glass {
			top -= 2 * GlassGap
			inset = max(8, inset-GlassGap)
		}
		ui.Row(c).Height(top).Shrink(0).Padding(0, 8, 0, inset).AlignItems(ui.Center).DragWindow().Children(func() {
			ui.Spacer(c)
			if a.toolBtn(c, "panel-left", "隐藏边栏和列表  ⌘\\", shapeSm, false).Clicked() {
				a.PanelCollapsed = !a.PanelCollapsed
			}
		})
		if layout != LayoutMail {
			a.searchBox(c, "搜索", 0).Margin(0, 8, 8, 8)
		}
		padTop := float32(0)
		if layout == LayoutMail {
			padTop = 2
		}
		ui.Scroll(c).Grow(1).MinHeight(0).Padding(padTop, 8, 12, 8).Children(func() {
			ui.Column(c).AlignItems(ui.Stretch).Children(func() {
				for _, m := range macModules {
					r := a.navRow(c.Key(m.Sec), look, m.Icon, m.Label, a.Section == m.Sec, false, 8, nil, func(bool) {
						if m.Sec == SecTodos {
							a.navCount(c, n.Todos)
						}
					})
					r.Tooltip(m.Label + "  " + m.Keys)
					if r.Clicked() {
						a.Go(m.Sec)
					}
				}
				ui.Column(c).Margin(2, 0, 0, 0).AlignItems(ui.Stretch).Children(func() { a.FolderNav(c, false) })
				trash := a.navRow(c.Key("trash"), look, "trash-2", "回收站", a.Section == SecTrash, false, 8, nil, func(bool) { a.navCount(c, n.Trash) })
				trash.Tooltip("回收站  G R（可把笔记拖到这里）")
				if _, over := ui.DragOver[NoteDrag](trash); over {
					trash.Background(p.Red.Alpha(0.14)).InsetShadow(0, 0, 0, 1, p.Red)
				}
				if d, ok := ui.Drop[NoteDrag](trash); ok {
					a.navTrashNotes(c, d.IDs)
				}
				if trash.Clicked() {
					a.Go(SecTrash)
				}
				if tags := a.tags(); len(tags) > 0 {
					a.navGroupHeader(c, "标签", 12)
					for _, t := range tags {
						on := a.Section == SecNotes && a.Tag == t.Tag
						r := a.navRow(c.Key("tag:"+t.Tag), look, "hash", t.Tag, on, false, 8, nil, nil).Tooltip("#" + t.Tag)
						if r.Clicked() {
							if on {
								a.ShowNotes("", "")
							} else {
								a.ShowNotes("", t.Tag)
							}
						}
					}
				}
			})
		})
		foot := ui.Column(c).Shrink(0).Padding(4, 8, 8, 8).AlignItems(ui.Stretch)
		if !glass {
			foot.BorderWidth(1, 0, 0, 0).BorderColor(a.macTone().Sep)
		}
		foot.Children(func() {
			a.footStatus(c)
			ui.Row(c).Height(Ctl).Gap(2).AlignItems(ui.Center).Children(func() {
				a.syncStatus(c, true)
				ui.Box(c).Grow(1).MinWidth(4)
				if a.toolBtn(c, themeIcon[a.Prefs.Theme], "切换外观", shapeSm, false).Tooltip("外观：" + themeLabel[a.Prefs.Theme] + "  ⌘⇧D").Clicked() {
					a.cycleTheme()
				}
				if a.toolBtn(c, "keyboard", "快捷键", shapeSm, false).Clicked() {
					a.Settings = "shortcuts"
				}
				if a.toolBtn(c, "settings", "设置  ⌘,", shapeSm, a.Settings != "").Clicked() {
					a.Settings = "general"
				}
			})
		})
	})
}

// footStatus is the line above the footer's buttons: which copy this is
// and a waiting update, gone when neither.
func (a *App) footStatus(c *ui.Context) {
	_, upd := a.updateState()
	env := filepath.Base(a.Svc.DataDir)
	if !upd && !strings.HasPrefix(env, "Daily Notebook ") {
		return
	}
	ui.Row(c).Wrap().Gap(4).GapX(6).Padding(4, 0, 0, 0).AlignItems(ui.Center).Children(func() {
		a.envChip(c)
		a.updateBadge(c, true)
	})
}

// ---------- 邮件 and the documents' bars ----------

// mailToolbar is 邮件's toolbar across everything right of the sidebar: the
// list's own header over the list, then the page's view buttons and search.
func (a *App) mailToolbar(c *ui.Context) {
	p := a.P()
	sv := a.SectionView(a.Section)
	collapsed := a.PanelCollapsed || a.Focus
	bar := ui.Row(c).Height(a.Layout().Titlebar()).Shrink(0).AlignItems(ui.Center).Background(p.BgMain).
		BorderWidth(0, 0, 1, 0).BorderColor(p.Border).DragWindow()
	if collapsed {
		bar.Padding(0, 0, 0, insetLeft(c, 0)+8)
	}
	bar.Children(func() {
		if a.PanelCollapsed && !a.Focus {
			if a.toolBtn(c, "panel-left", "显示边栏和列表  ⌘\\", shapeSm, false).Clicked() {
				a.PanelCollapsed = false
			}
		}
		ui.Row(c).Width(a.Prefs.ListW).Shrink(0).FillHeight().ClipX().Hidden(collapsed).AlignItems(ui.Stretch).Children(func() {
			if sv != nil {
				a.ColHeader(c, sv.ListTitle(), func() { sv.ListActions(c) }).Grow(1).MinWidth(0)
			}
		})
		ui.Row(c).Grow(1).MinWidth(0).FillHeight().Padding(0, 8).Gap(2).AlignItems(ui.Center).Children(func() {
			if a.PanelCollapsed {
				a.crumbs(c, true)
			}
			ui.Spacer(c)
			if isDocSection(a.Section) {
				a.splitFocusBtns(c, shapeSm)
			}
			a.searchBox(c, "搜索全部内容", 220).Margin(0, 0, 0, 8)
		})
	})
}

// mailPathBar is 邮件's path bar under the page: where the document lives,
// its words, its state.
func (a *App) mailPathBar(c *ui.Context) {
	p := a.P()
	d := a.docFor("main")
	var place string
	switch d.Kind {
	case "journal":
		place = "日记 / " + store.LongDate(d.Date)
	case "note":
		place = "笔记 / 未归档"
		if a.Store != nil {
			n := Load(a, "note:"+d.ID, func() (*store.Note, error) { return a.Store.GetNote(d.ID) })
			if n != nil && n.FolderID != nil {
				if f := a.folderTree().ByID[*n.FolderID]; f != nil {
					place = "笔记 / " + f.PathLabel()
				}
			}
		}
	}
	ui.Row(c).Height(StatusH).Shrink(0).Padding(0, 12).Gap(6).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(p.Border).Children(func() {
		if place != "" {
			ui.Row(c).Gap(4).MinWidth(0).Shrink(1).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, Icon("folder")).Size(12, 12).Shrink(0).TextColor(p.Text3)
				Txt(c, place, FsXs, p.Text3).SingleLine().MinWidth(0)
			})
		}
		ui.Spacer(c)
		if a.Doc != nil {
			Txt(c, a.docStateText(), FsXs, p.Text3).NoWrap().FontFeatures("tnum")
		}
	})
}

// docState is the document's word count and save state, as the status bar
// has them, for the macOS layouts' toolbars.
func (a *App) docState(c *ui.Context) {
	if a.Doc == nil {
		return
	}
	mr := float32(12)
	if a.Layout() == LayoutGlass {
		mr = 4
	}
	Txt(c, a.docStateText(), FsXs, a.P().Text3).NoWrap().FontFeatures("tnum").Margin(0, mr, 0, 0)
}

// docViewButtons are split and focus, the console title bar's buttons for
// documents, in the macOS toolbars (液态玻璃's capsule sizes them).
func (a *App) docViewButtons(c *ui.Context) {
	s := shapeSm
	if a.Layout() == LayoutGlass {
		s = shapeCapsule
	}
	ui.Row(c).Gap(2).AlignItems(ui.Center).Children(func() {
		a.splitFocusBtns(c, s)
	})
}
