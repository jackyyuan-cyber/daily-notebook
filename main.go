// Daily Notebook: notes, journal, todos and a ledger in one local-first app.
//
// Go owns everything: the data (internal/store), sync, MCP and sharing, and
// the window, drawn on the GPU by MyGo's native UI (package gui). The only
// web page left is the document editor (editor/), which each editor pane of
// the window shows in a web view, calling the store through bindings.
package main

import (
	"fmt"
	"log"
	"os"

	"daily-notebook/gui"
	"daily-notebook/internal/sharer"
	"daily-notebook/internal/store"

	"github.com/egoist/mygo"
	// MyGo's own strings (calendars, date fields, menus by role) in Chinese.
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/ui"
)

// app is the window's state, made once and given to every main window.
var app *gui.App

// Shell exposes platform features the page cannot reach on its own.
type Shell struct{}

// Environment tells the page which copy of the app this is.
func (Shell) Environment() Environment { return currentEnv }

// SetTheme sets the app appearance: "light", "dark" or "system".
func (Shell) SetTheme(mode string) {
	switch mode {
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}

// setLayout applies the layout to the window: the macOS ones ("mac", "mail",
// "glass") put the sidebar material behind the view, which only their
// sidebar lets through; "console" paints every pixel itself, so the window
// needs none. Into or out of 液态玻璃 the traffic lights move, which takes a
// new window (layout.go), showing the same state.
func setLayout(layout string) {
	saveLayout(layout)
	winMu.Lock()
	w, made := mainWin, windowLayout
	winMu.Unlock()
	if w == nil {
		return
	}
	if !sameLights(layout, made) {
		// Closing first saves its frame under the state key, which the new one takes.
		w.Close()
		openWindow()
		return
	}
	if layout != "console" {
		w.SetVibrancy(mygo.VibrancySidebar)
	} else {
		w.SetVibrancy(mygo.VibrancyNone)
	}
}

func main() {
	// `<app> mcp`: the stdio relay an MCP client starts (mcp.go), no window.
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		os.Exit(runMCPRelay())
	}
	setupEnvironment(mygo.App)
	// The app is written in Chinese: MyGo's own controls (calendars, date
	// fields, menus by role) speak it too, with weeks from Monday.
	mygo.App.SetLanguages("zh-Hans")

	cloud := &Cloud{}
	media := &Media{cloud: cloud}
	// `mygo generate` (which `mygo dev` runs too) starts the app only to
	// read the bindings: register them and let Run write the client, before
	// touching the database or any service.
	if os.Getenv("MYGO_GENERATE") != "" {
		bindEditorPage(gui.New(nil, gui.Services{}), cloud, media)
		if err := mygo.App.Run(); err != nil {
			log.Fatal(err)
		}
		return
	}

	st, err := store.OpenIn(currentEnv.DataDir)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	share := &Share{}
	var sharing *sharer.Service
	views := guiServices(cloud, func() sharer.ShareService { return sharing })
	app = gui.New(st, gui.Services{
		DataDir:         currentEnv.DataDir,
		SetTheme:        Shell{}.SetTheme,
		SetLayout:       setLayout,
		ShowQuickPanel:  showQuick,
		CheckForUpdates: func() { go Updates{}.Check() },
		Get:             func(name string) any { return views[name] },
	})
	sharing = startSharing(app, st, share, media)
	bindEditorPage(app, cloud, media)

	mygo.App.WhenReady(func() {
		Shell{}.SetTheme(app.Prefs.Theme)
		// Videos stream from media://localhost/<file> (with range requests).
		if err := serveMedia(); err != nil {
			log.Printf("media: %v", err)
		}
		startTempCleaner()
		mygo.App.SetMenu(buildMenu())
		openWindow()
		startSync(app, st, cloud)
		setupQuick()
		setupUpdates(cloud)
		if err := startMCP(); err != nil {
			log.Printf("mcp: %v", err)
		}
	})
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			openWindow()
		}
	})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		if s, ok := app.Sync.(*syncService); ok {
			s.Stop()
		}
		sharing.Stop()
		app.Close()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
	st.Close()
}

// bindEditorPage binds what the editor page calls: Store and Editor, and
// besides them sync settings, attachments and link previews.
func bindEditorPage(a *gui.App, cloud *Cloud, media *Media) {
	gui.BindEditor(a)
	mygo.Bind(cloud)
	mygo.Bind(media)
	mygo.Bind(Web{})
}

func command(name string) func(*mygo.MenuItem, *mygo.Window) {
	return func(_ *mygo.MenuItem, w *mygo.Window) {
		if w != nil {
			w.Update(func() { app.RunCommand(name) })
		}
	}
}

func buildMenu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: "文件", Submenu: []*mygo.MenuItem{
			{Label: "新建笔记", Accelerator: "CmdOrCtrl+N", Click: command("new-note")},
			{Label: "今天的日记", Accelerator: "CmdOrCtrl+J", Click: command("today")},
			{Label: "新建待办", Accelerator: "CmdOrCtrl+Shift+T", Click: command("new-todo")},
			{Label: "记一笔", Accelerator: "CmdOrCtrl+Shift+L", Click: command("new-transaction")},
			mygo.Separator(),
			{Label: "搜索", Accelerator: "CmdOrCtrl+K", Click: command("search")},
			{Label: "命令…", Accelerator: "CmdOrCtrl+P", Click: command("commands")},
			mygo.Separator(),
			{Label: "立即同步", Accelerator: "CmdOrCtrl+Alt+S", Click: command("sync")},
			{Label: "设置…", Accelerator: "CmdOrCtrl+,", Click: command("settings")},
			{Label: "检查更新…", Click: command("check-updates")},
			mygo.Separator(),
			{Label: "关闭标签页", Accelerator: "CmdOrCtrl+W", Click: command("close-tab")},
			{Label: "关闭窗口", Accelerator: "CmdOrCtrl+Shift+W", Role: mygo.RoleClose},
		}},
		{Role: mygo.RoleEditMenu},
		{Label: "显示", Submenu: []*mygo.MenuItem{
			{Label: "显示/隐藏列表", Accelerator: "CmdOrCtrl+\\", Click: command("toggle-sidebar")},
			{Label: "专注模式", Accelerator: "CmdOrCtrl+.", Click: command("focus")},
			{Label: "在右侧打开 / 关闭分屏", Accelerator: "CmdOrCtrl+Alt+\\", Click: command("split")},
			{Label: "切换浅色/深色", Accelerator: "CmdOrCtrl+Shift+D", Click: command("toggle-theme")},
			mygo.Separator(),
			{Role: mygo.RoleReload},
			{Role: mygo.RoleToggleFullScreen},
		}},
		{Label: "标签页", Submenu: tabMenu()},
		{Role: mygo.RoleWindowMenu},
	})
}

// tabMenu lists ⌘1–⌘9 (⌘9 is the last tab) and next / previous.
func tabMenu() []*mygo.MenuItem {
	items := []*mygo.MenuItem{
		{Label: "下一个标签页", Accelerator: "CmdOrCtrl+Shift+]", Click: command("next-tab")},
		{Label: "上一个标签页", Accelerator: "CmdOrCtrl+Shift+[", Click: command("prev-tab")},
		mygo.Separator(),
	}
	for i := 1; i <= 9; i++ {
		label := fmt.Sprintf("第 %d 个标签页", i)
		if i == 9 {
			label = "最后一个标签页"
		}
		items = append(items, &mygo.MenuItem{
			Label:       label,
			Accelerator: fmt.Sprintf("CmdOrCtrl+%d", i),
			Click:       command(fmt.Sprintf("tab-%d", i)),
		})
	}
	return items
}

func openWindow() {
	layout := string(app.Layout())
	lights, toolbar := trafficLights(layout)
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:          "Daily Notebook",
		Width:          1280,
		Height:         820,
		MinWidth:       900,
		MinHeight:      560,
		TitleBarStyle:  mygo.TitleBarHidden,
		TitleBarHeight: toolbar,
		// The 14pt traffic lights, centred in the layout's top toolbar.
		TrafficLightPosition: lights,
		BackgroundColor:      "light-dark(#ffffff, #121315)", // BgMain in gui/theme.go
		// The macOS layouts' source list shows the material through the
		// view, which paints everything else itself.
		Transparent: true,
		Vibrancy:    vibrancyFor(layout),
		StateKey:    "main",
		Content:     ui.View(app.View),
	})
	app.Attach(w)
	w.OnFocus(syncFocused)
	winMu.Lock()
	mainWin, windowLayout = w, layout
	winMu.Unlock()
	w.OnClosed(func() {
		app.Close()
		winMu.Lock()
		if mainWin == w {
			mainWin = nil
		}
		winMu.Unlock()
	})
}

func vibrancyFor(layout string) mygo.Vibrancy {
	if layout == "console" {
		return mygo.VibrancyNone
	}
	return mygo.VibrancySidebar
}
