package gui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

// The settings dialog (⌘,), Settings.tsx: general preferences, sync, AI
// access, sharing, updates and the shortcuts, one page each beside a list
// of the pages. It shows while App.Settings names a page.

var settingsPages = []struct {
	id    SettingsPage
	label string
	icon  string
}{
	{"general", "通用", "sliders-horizontal"},
	{"sync", "同步", "cloud"},
	{"ai", "AI 接入", "bot"},
	{"share", "分享", "globe"},
	{"update", "版本与更新", "circle-arrow-up"},
	{"shortcuts", "快捷键", "keyboard"},
}

// settingsUI is what the dialog keeps across frames. A page's own state
// starts afresh each time the page is shown, as the React panes remounted.
type settingsUI struct {
	page    SettingsPage
	confirm confirm

	pickColor bool
	color     ui.Color
	quickBusy bool
	quickErr  string

	sync  *syncPane
	mcp   *mcpPane
	share *sharePane
	upd   *updatePane
}

func (a *App) settingsUI() *settingsUI {
	return Local(a, "settings", func() *settingsUI { return &settingsUI{} })
}

func init() {
	registerOverlay(50, func(a *App, c *ui.Context) { a.settingsDialog(c) })
	QuickKeysLabel = func(a *App) string {
		q := a.quickAPI()
		if q == nil {
			return ""
		}
		return quickKeysText(q.Shortcut().Keys)
	}
}

func (a *App) settingsDialog(c *ui.Context) {
	st := a.settingsUI()
	if a.Settings == "" {
		if st.page != "" {
			*st = settingsUI{}
		}
		return
	}
	page := a.Settings
	if !slices.ContainsFunc(settingsPages, func(p struct {
		id    SettingsPage
		label string
		icon  string
	}) bool {
		return p.id == page
	}) {
		page = "general"
	}
	if st.page != page {
		st.page = page
		st.sync, st.mcp, st.share, st.upd = nil, nil, nil, nil
		st.pickColor, st.quickErr = false, ""
	}
	s := a.stx(c)
	p := s.p
	open := s.modal("settings", 760, 560, "设置", func() {
		ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Width(176).Shrink(0).Gap(2).Padding(12, 8).AlignItems(ui.Stretch).
				Background(p.BgSidebar).BorderWidth(0, 1, 0, 0).BorderColor(p.Border).Children(func() {
				Txt(c, "设置", FsSm, p.Text3).FontWeight(500).Height(24).Padding(0, 8).Margin(0, 0, 4, 0)
				for _, pg := range settingsPages {
					if a.settingsNavItem(c, pg.id, pg.label, pg.icon, pg.id == page) {
						a.Settings = pg.id
					}
				}
			})
			ui.Column(c).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
				for _, pg := range settingsPages {
					if pg.id == page {
						s.modalHead(pg.label, func() { a.Settings = "" })
					}
				}
				ui.Scroll(c.Key("settings-" + string(page))).Grow(1).MinHeight(0).Children(func() {
					switch page {
					case "general":
						a.generalPane(s, st)
					case "sync":
						a.syncPane(s, st)
					case "ai":
						a.mcpPane(s, st)
					case "share":
						a.sharePane(s, st)
					case "update":
						a.updatePane(s, st)
					case "shortcuts":
						a.shortcutsPane(s)
					}
				})
			})
		})
	})
	st.confirm.show(c)
	if !open {
		a.Settings = ""
	}
}

func (a *App) settingsNavItem(c *ui.Context, id SettingsPage, label, icon string, on bool) bool {
	p := a.P()
	// Current, not Selected: Selected paints the row in the system accent
	// over the selection the layout draws itself.
	b := ui.ButtonBase(c.Key(id)).Height(RowH).Padding(0, 8).Gap(8).Radius(Radius).Justify(ui.Start).Label(label)
	if on {
		b.Current(ui.CurrentPage)
	}
	color, iconColor := p.Text2, p.Text3
	mac, glass := a.Layout() == LayoutMac, a.Layout() == LayoutGlass
	switch {
	case glass:
		b.Radius(RadiusLg)
		a.glassRowStates(b, on)
		if on {
			color, iconColor = p.Text, p.Accent
		} else if b.Hovered() {
			color = p.Text
		}
	case on && (mac || a.consoleMotion()):
		color, iconColor = p.Text, p.Accent // the selection glides
	case on:
		b.Background(p.Selected)
		color, iconColor = p.Text, p.Accent
	case b.Hovered():
		b.Background(p.Hover)
		color = p.Text
	}
	a.fadeHover(b)
	b.Children(func() {
		switch {
		case on && glass:
			a.glassSelection(c, "settings", RadiusLg)
		case on && a.consoleMotion():
			a.navTile(c, b, "settings")
		case on && mac:
			a.selFill(c, "settings", Radius, p.Selected)
		}
		ui.Icon(c, Icon(icon)).Size(15, 15).TextColor(iconColor)
		t := Txt(c, label, Fs, color).NoWrap()
		if on {
			t.FontWeight(500)
		}
		if id == "update" && a.hasUpdate() {
			ui.Spacer(c)
			ui.Box(c).Size(6, 6).Radius(3).Background(p.Accent).Role(ui.RoleImage).Label("有新版本")
		}
	})
	return b.Clicked()
}

// hasUpdate reports a newer version found or downloaded.
func (a *App) hasUpdate() bool {
	u := a.updatesAPI()
	if u == nil {
		return false
	}
	s := u.State().Status
	return s == "available" || s == "ready"
}

// unavailable is a page that only says it cannot work here.
func (s stx) unavailable(text string) {
	s.body(func() { s.hint(text).Margin(0) })
}

// ---------- 通用 ----------

var themeOpts = []segOpt{{value: "system", label: "跟随系统"}, {value: "light", label: "浅色"}, {value: "dark", label: "深色"}}

var layoutTips = map[Layout]string{
	LayoutConsole: "图标栏、命令条、标签页和状态栏，键盘优先",
	LayoutMac:     "半透明边栏，每一栏顶部有自己的工具栏",
	LayoutMail:    "一条工具栏横跨列表和正文，正文下面是路径栏",
	LayoutGlass:   "边栏浮在窗口里，正文的按钮收进胶囊",
}

func (a *App) generalPane(s stx, st *settingsUI) {
	c, p := s.c, s.p
	s.body(func() {
		s.group("外观", true)
		s.row("主题", false, nil, func() {
			ui.Row(c).Tooltip("⌘⇧D 在浅色和深色之间切换").Children(func() {
				if v := s.seg("theme", a.Prefs.Theme, themeOpts, false); v != "" {
					a.SetPrefs(func(pr *Prefs) { pr.Theme = v })
				}
			})
		})
		s.row("主题色", false, nil, func() { a.accentSwatches(s, st) })
		s.row("布局", false, nil, func() {
			var opts []segOpt
			for _, l := range Layouts {
				opts = append(opts, segOpt{value: string(l), label: LayoutLabel(l), tip: layoutTips[l]})
			}
			if v := s.seg("layout", string(a.Prefs.Layout), opts, false); v != "" {
				a.SetPrefs(func(pr *Prefs) { pr.Layout = Layout(v) })
			}
		})
		s.group("速记", false)
		a.quickShortcutRow(s, st)
		s.group("笔记", false)
		on := a.AutoLocalizeOn()
		s.row("粘贴时下载外链资源", false, func() { s.rowHint("网络图片和视频存进笔记，随同步上传") }, func() {
			if s.toggle(&on, "粘贴时下载外链资源", false) {
				a.SetAutoLocalize(on)
			}
		})
		_ = p
	})
}

// accentSwatches are the presets, then the custom color, which opens a picker.
func (a *App) accentSwatches(s stx, st *settingsUI) {
	c, p := s.c, s.p
	accent := a.Prefs.Accent
	custom := isHex(string(accent))
	check := ui.Hex("#ffffff")
	if p.Dark {
		check = ui.Hex("#17140e")
	}
	shade := func(sh struct{ Light, Dark string }) ui.Color {
		if p.Dark {
			return ui.Hex(sh.Dark)
		}
		return ui.Hex(sh.Light)
	}
	rim := ui.RGBA(0, 0, 0, 0.12)
	if p.Dark {
		rim = ui.RGBA(255, 255, 255, 0.1)
	}
	// Each swatch sits in a ring that shows when it is the one chosen (the
	// CSS outline 2px out from it); the rings touch, so the swatches stand 8 apart.
	swatch := func(key, label string, color ui.Color, on bool, wheel bool) ui.Element {
		ring := ui.ButtonBase(c.Key(key)).Size(26, 26).Radius(13).Border(2, ui.Transparent).
			Label(label).Tooltip(label).Role(ui.RoleRadio).Checked(on)
		if on {
			ring.Border(2, color)
		}
		ring.Children(func() {
			dot := ui.Row(c).Size(18, 18).Radius(9).Center().InsetShadow(0, 0, 0, 1, rim)
			if wheel {
				var stops []ui.GradientStop
				hues := []string{"#e5484d", "#f5a524", "#e8d44d", "#46a758", "#12a5b0", "#3e63dd", "#8e4ec6", "#d6409f", "#e5484d"}
				for i, h := range hues {
					stops = append(stops, ui.GradientStop{Color: ui.Hex(h), At: float32(i) / float32(len(hues)-1)})
				}
				dot.ConicGradient(ui.ConicGradient{Stops: stops})
			} else {
				dot.Background(color)
			}
			dot.Children(func() {
				if on {
					ui.Icon(c, Icon("check")).Size(11, 11).TextColor(check)
				}
			})
		})
		return ring
	}
	ui.Row(c).AlignItems(ui.Center).Role(ui.RoleRadioGroup).Label("主题色").Children(func() {
		for _, pr := range Accents {
			on := string(accent) == pr.ID
			if swatch(pr.ID, pr.Label, shade(struct{ Light, Dark string }{pr.Light, pr.Dark}), on, false).Clicked() {
				a.SetPrefs(func(x *Prefs) { x.Accent = Accent(pr.ID) })
			}
		}
		tip := "自定义颜色"
		if custom {
			tip = "自定义 " + string(accent) + "，深色下自动调亮"
		}
		cs := AccentShades(accent)
		w := swatch("custom", tip, shade(cs), custom, !custom)
		if w.Clicked() {
			st.pickColor = !st.pickColor
			st.color = ui.Hex(cs.Light)
		}
		pick := ui.Popover(c, w, &st.pickColor, func() {
			ui.Column(c).Width(240).Padding(4).Children(func() {
				if ui.ColorPicker(c, &st.color).Label("自定义颜色").Changed() {
					hex := colorHex(st.color)
					a.SetPrefs(func(x *Prefs) { x.Accent = Accent(hex) })
				}
			})
		})
		if pick.Valid() {
			popIn(pick)
		}
	})
}

func colorHex(c ui.Color) string {
	const digits = "0123456789abcdef"
	b := []byte{'#', 0, 0, 0, 0, 0, 0}
	for i, v := range []uint8{c.R, c.G, c.B} {
		b[1+2*i], b[2+2*i] = digits[v>>4], digits[v&15]
	}
	return string(b)
}

// ---------- The quick capture shortcut ----------

// DefaultQuickKeys is the shortcut before the Go side answers.
const DefaultQuickKeys = "Alt+Space"

// quickPresets are the keys offered; "" turns the shortcut off.
var quickPresets = []string{"Alt+Space", "Ctrl+Alt+Space", "Shift+Alt+Space", "Ctrl+Alt+Cmd+J", ""}

var keyMods = []struct {
	names []string
	sym   string
}{
	{[]string{"ctrl", "control"}, "⌃"},
	{[]string{"alt", "option"}, "⌥"},
	{[]string{"shift"}, "⇧"},
	{[]string{"cmd", "command", "cmdorctrl", "commandorcontrol", "meta", "super"}, "⌘"},
}

// quickKeysText is keysLabel: "Ctrl+Alt+Space" as macOS writes it, "⌃⌥Space";
// "" reads as off.
func quickKeysText(keys string) string {
	if keys == "" {
		return "关闭"
	}
	var parts []string
	for _, p := range strings.Split(keys, "+") {
		parts = append(parts, strings.ToLower(strings.TrimSpace(p)))
	}
	isMod := func(p string) bool {
		for _, m := range keyMods {
			if slices.Contains(m.names, p) {
				return true
			}
		}
		return false
	}
	var out strings.Builder
	for _, m := range keyMods {
		if slices.ContainsFunc(parts, func(p string) bool { return slices.Contains(m.names, p) }) {
			out.WriteString(m.sym)
		}
	}
	for _, p := range parts {
		if !isMod(p) {
			if len([]rune(p)) == 1 {
				out.WriteString(strings.ToUpper(p))
			} else if p != "" {
				out.WriteString(strings.ToUpper(p[:1]) + p[1:])
			}
			break
		}
	}
	return out.String()
}

func (a *App) quickShortcutRow(s stx, st *settingsUI) {
	c, p := s.c, s.p
	q := a.quickAPI()
	if q == nil {
		s.row("全局快捷键", false, func() { s.rowHint("仅桌面应用可用") }, func() {
			v := quickKeysText(DefaultQuickKeys)
			ui.Select(c, &v, []string{v}).Width(160).Height(Ctl).Disabled(true)
		})
		return
	}
	state := q.Shortcut()
	keys := state.Keys
	options := quickPresets
	if !slices.Contains(quickPresets, keys) {
		options = append([]string{keys}, quickPresets...)
	}
	var labels []string
	for _, k := range options {
		labels = append(labels, quickKeysText(k))
	}
	hint := func() {
		switch {
		case keys != "" && !state.Active:
			ui.Row(c).Gap(4).AlignItems(ui.Start).Children(func() {
				ui.Icon(c, Icon("triangle-exclamation-point")).Size(12, 12).TextColor(p.Amber).Margin(4, 0, 0, 0)
				Txt(c, quickKeysText(keys)+" 未生效，可能被其他应用占用", FsSm, p.Amber).LineHeight(1.5).Grow(1).MinWidth(0)
			})
		case keys != "":
			s.rowHint("在任何应用里呼出速记框，记到今天的日记")
		default:
			s.rowHint("仍可从命令面板打开速记框")
		}
	}
	s.row("全局快捷键", false, hint, func() {
		cur := quickKeysText(keys)
		if ui.Select(c.Key("quick-keys"), &cur, labels).Width(160).Height(Ctl).Label("全局快捷键").Disabled(st.quickBusy).Changed() {
			next := options[slices.Index(labels, cur)]
			st.quickBusy, st.quickErr = true, ""
			go func() {
				err := q.SetShortcut(next)
				a.Update(func() {
					st.quickBusy = false
					st.quickErr = errText(err)
				})
			}()
		}
		if s.button("试一下", "", btnOpt{}) && a.Svc.ShowQuickPanel != nil {
			a.Svc.ShowQuickPanel()
		}
	})
	if st.quickErr != "" {
		s.formError(st.quickErr, nil, "")
	}
}

// ---------- Pasted web resources ----------

// The editor downloads pasted web images and videos into the note while
// this is on (dn-auto-localize of the React UI), kept as a marker file in
// the data folder when turned off.
const autoLocalizeOffFile = "auto-localize-off"

// AutoLocalizeOn reports whether pasted web images and videos are
// downloaded into the note; the editor page reads it.
func (a *App) AutoLocalizeOn() bool {
	return Load(a, "auto-localize", func() (bool, error) {
		if a.Svc.DataDir == "" {
			return true, nil
		}
		_, err := os.Stat(filepath.Join(a.Svc.DataDir, autoLocalizeOffFile))
		return err != nil, nil
	})
}

// SetAutoLocalize turns the download of pasted web resources on or off.
func (a *App) SetAutoLocalize(on bool) {
	if a.Svc.DataDir == "" {
		return
	}
	f := filepath.Join(a.Svc.DataDir, autoLocalizeOffFile)
	if on {
		_ = os.Remove(f)
	} else {
		_ = os.WriteFile(f, nil, 0o600)
	}
	delete(a.cache, "auto-localize")
	a.Invalidate()
}

// ---------- 快捷键 ----------

func (a *App) shortcutsPane(s stx) {
	c, p := s.c, s.p
	s.body(func() {
		// One row per action: some commands share keys (open / close the split).
		seen := map[string]bool{}
		ui.Column(c).AlignItems(ui.Stretch).Children(func() {
			for _, cmd := range Commands() {
				keys := cmd.KeysLabel(a)
				if keys == "" || seen[keys] {
					continue
				}
				seen[keys] = true
				ui.Row(c.Key(cmd.ID)).Height(32).Gap(8).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
					if cmd.Icon != "" {
						ui.Icon(c, Icon(cmd.Icon)).Size(14, 14).TextColor(p.Text3)
					}
					Txt(c, cmd.Label, Fs, p.Text).Grow(1).MinWidth(0).SingleLine()
					ui.Row(c).Gap(4).Children(func() {
						for _, k := range strings.Split(keys, " ") {
							a.Kbd(c, k)
						}
					})
				})
			}
		})
		s.hint("「G D」是先按 G 再按 D，输入文字时不生效").Margin(8, 0, 0, 0)
	})
}
