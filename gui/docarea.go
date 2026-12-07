package gui

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The editor area of notes and journal (DocArea.tsx): the tab strip, the
// active document, and optionally a second one to its right with a
// draggable divider. Each pane is a web view showing the editor page
// (editor/), which hears what to show through EditorShow and reads and
// writes the document through the bound Store (editorbridge.go).

// EditorDoc tells an editor page what to show and how.
type EditorDoc struct {
	Pane string `json:"pane"` // "main" or "split"
	// Kind is "note", "journal" or "" for nothing.
	Kind    string `json:"kind"`
	ID      string `json:"id,omitempty"`
	Date    string `json:"date,omitempty"`
	Primary bool   `json:"primary"`

	Theme   string `json:"theme"` // "light" or "dark", resolved
	Accent  string `json:"accent"`
	Layout  string `json:"layout"`
	Wide    bool   `json:"wide"`
	Outline bool   `json:"outline"`
	Focus   bool   `json:"focus"`
	// AutoLocalize downloads the pictures of web links pasted in (Settings).
	AutoLocalize bool `json:"autoLocalize"`
}

// EditorShow tells one editor page what to show; it pulls the same with
// Editor.Doc when it loads.
var EditorShow = mygo.NewEvent[EditorDoc]("editorShow")

// editorPanes are the two web views and what each was last told.
type editorPanes struct {
	a           *App
	main, split *mygo.WebView
	told        map[*mygo.WebView]EditorDoc
}

// EditorURL is the editor page; tests and the dev server may change it.
var EditorURL = "/"

func newEditorPanes(a *App) *editorPanes {
	e := &editorPanes{a: a, told: map[*mygo.WebView]EditorDoc{}}
	mk := func(pane string) *mygo.WebView {
		wv, err := a.Win.NewWebView(mygo.WebViewOptions{
			URL:             EditorURL + "?pane=" + pane,
			BackgroundColor: "light-dark(#ffffff, #121315)",
			Transparent:     true,
		})
		if err != nil {
			log.Printf("gui: editor web view: %v", err)
		}
		return wv
	}
	e.main, e.split = mk("main"), mk("split")
	return e
}

// docFor is what pane shows now.
func (a *App) docFor(pane string) EditorDoc {
	theme := "light"
	if a.P().Dark {
		theme = "dark"
	}
	d := EditorDoc{Pane: pane, Primary: pane == "main", Theme: theme, Accent: string(a.Prefs.Accent), Layout: string(a.Layout()),
		Wide: a.WideDoc, Outline: a.Outline, Focus: a.Focus, AutoLocalize: a.AutoLocalizeOn()}
	var t *Tab
	if pane == "split" {
		t = a.Split
		if t == nil && a.Layout() == LayoutMail {
			t = a.mailState().split // still sliding out
		}
	} else if at := a.ActiveTab(); at != nil && (at.IsNote() == (a.Section == SecNotes)) {
		// A tab of the other kind stays in the strip but this section shows its own.
		t = at
	}
	if t != nil {
		d.Kind, d.ID, d.Date = t.Kind, t.ID, t.Date
	}
	return d
}

// PaneOf names the pane a web view's page belongs to.
func (a *App) PaneOf(p *mygo.Page) string {
	if a.editors != nil && a.editors.split != nil && a.editors.split.Page() == p {
		return "split"
	}
	return "main"
}

// tell sends each page what it shows, when that changed.
func (e *editorPanes) tell() {
	for pane, wv := range map[string]*mygo.WebView{"main": e.main, "split": e.split} {
		if wv == nil {
			continue
		}
		d := e.a.docFor(pane)
		if e.told[wv] == d {
			continue
		}
		e.told[wv] = d
		if err := EditorShow.EmitPage(wv.Page(), d); err != nil {
			delete(e.told, wv)
		}
	}
}

// DocArea is the page of the notes and journal sections.
func (a *App) DocArea(c *ui.Context) {
	p := a.P()
	d := a.docFor("main")
	a.docBar(c)
	panes := ui.Row(c.Key("panes")).Grow(1).MinHeight(0).AlignItems(ui.Stretch)
	// shown is how far the split pane is open; 邮件 slides it in and out.
	split, shown := a.Split, float32(1)
	if a.Layout() == LayoutMail {
		split, shown = a.mailSplit(panes) // layout_mail.go
	}
	// While it slides, the page already has the width it goes to.
	sliding := split != nil && shown < 1
	panes.Children(func() {
		main := ui.Column(c.Key("pane-main")).MinWidth(0).AlignItems(ui.Stretch)
		if split != nil && a.Split != nil {
			main.BasisPercent(a.Prefs.SplitRatio * 100).Grow(0).Shrink(1)
		} else {
			main.Grow(1)
		}
		main.Children(func() {
			if d.Kind == "" {
				title := "没有打开的笔记"
				if a.Section == SecJournal {
					title = "没有打开的日记"
				}
				a.Empty(c, title, nil)
				return
			}
			if a.editors != nil && a.editors.main != nil {
				ui.WebView(c, a.editors.main).Grow(1)
			}
		})
		if split != nil {
			if !sliding {
				a.splitDivider(c)
			}
			pane := ui.Column(c.Key("pane-split")).MinWidth(0).AlignItems(ui.Stretch).BorderWidth(0, 0, 0, 1).BorderColor(p.Border)
			if sliding {
				a.mailSlide(panes, pane, shown) // layout_mail.go
			} else {
				pane.Grow(1)
			}
			pane.Children(func() {
				if a.editors != nil && a.editors.split != nil {
					ui.WebView(c, a.editors.split).Grow(1)
				}
			})
		}
	})
	if a.Layout() == LayoutMail && !a.Focus {
		a.mailPathBar(c)
	}
	if a.editors != nil {
		a.editors.tell()
	}
	// Focus mode hides every way out; with nothing left to write in, leave it.
	if a.Focus && d.Kind == "" {
		a.Focus = false
	}
}

// docBar is the bar over the document: the tabs, and in the macOS layouts
// what the console's title bar and status bar hold for it.
func (a *App) docBar(c *ui.Context) {
	if a.Focus {
		return
	}
	p := a.P()
	switch a.Layout() {
	case LayoutMac:
		// 备忘录: one toolbar with the tabs, then the document's state and view buttons.
		ui.Row(c).Height(a.Layout().Titlebar()).Shrink(0).Padding(0, 0, 0, a.revealInset(c)).AlignItems(ui.Center).
			Background(p.BgMain).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).DragWindow().Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Stretch).FillHeight().Children(func() { a.tabBar(c) })
			ui.Row(c).Gap(2).Padding(0, 8, 0, 16).AlignItems(ui.Center).Children(func() {
				a.docState(c)
				a.docViewButtons(c)
			})
		})
	case LayoutGlass:
		// 液态玻璃: the tabs and the buttons in capsules over the page.
		ui.Row(c).Height(a.Layout().Titlebar()).Shrink(0).Padding(0, 8, 0, 8+a.revealInset(c)).Gap(8).AlignItems(ui.Center).DragWindow().Children(func() {
			if len(a.Tabs) > 0 {
				a.glassCapsule(c, func() { a.tabBar(c) }).MinWidth(0).Shrink(1)
			}
			ui.Spacer(c)
			a.docState(c)
			a.glassCapsule(c, func() { a.docViewButtons(c) })
		})
	default:
		// The console, and 邮件 whose toolbar sits above the tabs.
		a.tabBar(c)
	}
}

func (a *App) splitDivider(c *ui.Context) {
	h := ui.Box(c.Key("split-divider")).Width(5).Margin(0, -2).ZIndex(2).Cursor(ui.CursorResizeEW).Label("拖动调整宽度，双击复原").Tooltip("拖动调整宽度，双击复原")
	if dx, _, ok := h.Dragged(); ok {
		w, _ := c.Size()
		listW := float32(0)
		if !a.PanelCollapsed {
			listW = a.Prefs.ListW
		}
		if span := w - listW; span > 0 {
			a.Prefs.SplitRatio = min(0.75, max(0.25, a.Prefs.SplitRatio+dx/span))
		}
	}
	if h.DoubleClicked() {
		a.Prefs.SplitRatio = 0.5
	}
}
