package gui

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// Settings → 版本与更新 (UpdatePane.tsx): the running version, the newer one
// with its notes, the download and the restart.

type updatePane struct {
	err      string
	checking bool // a check this page started
}

func (a *App) updatePane(s stx, st *settingsUI) {
	c, p := s.c, s.p
	api := a.updatesAPI()
	if api == nil {
		s.unavailable("软件更新仅在桌面应用中可用")
		return
	}
	if st.upd == nil {
		st.upd = &updatePane{}
	}
	up := st.upd
	u := api.State()
	checking := u.Status == "checking" || up.checking
	if checking || u.Status == "downloading" {
		// The updater reports to the web page by events; here the page looks again.
		c.After(300 * time.Millisecond)
	}
	hasNew := u.Status == "available" || u.Status == "downloading" || u.Status == "ready" || (u.Status == "error" && u.Version != "")
	s.body(func() {
		s.card(true, func() {
			s.cardRow("当前版本", func() { Money(Txt(c, u.Current, Fs, p.Text)) })
			last := "尚未检查"
			switch {
			case checking:
				last = "检查中…"
			case u.CheckedAt != "":
				if t, err := time.Parse(time.RFC3339, u.CheckedAt); err == nil {
					last = relTime(t.UnixMilli())
				}
			}
			s.cardText("上次检查", last)
		})
		if !u.Enabled {
			s.hint(u.Reason)
		}
		if u.Enabled && u.Status == "latest" && !checking {
			s.notice(false, false, "circle-check", "已是最新版本", "", nil)
		}
		if hasNew {
			ui.Column(c).Margin(16, 0, 0, 0).Padding(12, 16).Border(1, p.Border).Radius(Radius).AlignItems(ui.Stretch).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Baseline).Children(func() {
					Txt(c, "新版本 "+u.Version, Fs, p.Text).FontWeight(600)
					if d := releaseDate(u.Date); d != "" {
						Txt(c, d, FsSm, p.Text3)
					}
				})
				if u.Notes != "" {
					a.releaseNotes(s, u.Notes)
				}
				if u.Status == "downloading" {
					ui.Row(c).Gap(12).Margin(12, 0, 0, 0).AlignItems(ui.Center).Children(func() {
						v := 0.0
						if u.Total > 0 {
							v = float64(u.Downloaded) / float64(u.Total)
						}
						s.bar(v).Grow(1)
						text := "正在连接…"
						if u.Total > 0 {
							text = formatBytes(u.Downloaded) + " / " + formatBytes(u.Total)
						}
						Money(Txt(c, text, FsSm, p.Text3)).NoWrap()
					})
				}
				if u.Status == "ready" {
					s.notice(false, false, "shield-check", "已下载并通过签名校验。重启后生效，也会在下次退出时自动安装", "", nil)
				}
			})
		}
		if msg := orDefault(up.err, map[bool]string{true: u.Error}[u.Status == "error"]); msg != "" {
			s.formError(msg, nil, "")
		}
		if u.Enabled {
			s.row("自动检查更新", false, func() { s.rowHint("启动后和每 6 小时检查一次，不会自动下载") }, func() {
				on := u.AutoCheck
				if s.toggle(&on, "自动检查更新", false) {
					go func() {
						if err := api.SetAutoCheck(on); err != nil {
							a.Update(func() { up.err = err.Error() })
						}
					}()
				}
			})
		}
		s.hint("更新包从同步存储桶的 releases/ 读取，安装前校验签名")
		s.actions(nil, func() {
			if u.Enabled && u.Status != "ready" && u.Status != "downloading" {
				kind := btnPrimary
				if hasNew {
					kind = btnPlain
				}
				if s.button("检查更新", "refresh-cw", btnOpt{kind: kind, disabled: checking, spin: checking}) {
					up.err, up.checking = "", true
					go func() {
						_, err := api.Check()
						a.Update(func() { up.checking, up.err = false, errText(err) })
					}()
				}
			}
			if u.Status == "available" || u.Status == "error" && u.Version != "" {
				if s.button("下载并安装", "download", btnOpt{kind: btnPrimary}) {
					up.err = ""
					go func() {
						if err := api.Install(); err != nil {
							a.Update(func() { up.err = err.Error() })
						}
						a.Invalidate()
					}()
				}
			}
			if u.Status == "downloading" {
				s.button("正在下载…", "", btnOpt{kind: btnPrimary, disabled: true, spin: true})
			}
			if u.Status == "ready" && s.button("立即重启", "rotate-cw", btnOpt{kind: btnPrimary}) {
				// Save what is being edited, then restart into the new version.
				go func() {
					a.FlushEditors(2 * time.Second)
					time.Sleep(100 * time.Millisecond) // let flushed saves land
					api.Restart()
				}()
			}
		})
	})
}

// releaseDate is the release's day as zh-CN writes it: 2026/12/6.
func releaseDate(s string) string {
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			t = t.Local()
			return fmt.Sprintf("%d/%d/%d", t.Year(), int(t.Month()), t.Day())
		}
	}
	return ""
}

// formatBytes is "1.2 MB".
func formatBytes(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.0f KB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/1024/1024)
}

var (
	noteItem = regexp.MustCompile(`^\s*[-*]\s+(.*)$`)
	noteHead = regexp.MustCompile(`^#+\s*`)
	noteBold = regexp.MustCompile(`\*\*(.+?)\*\*`)
	noteCode = regexp.MustCompile("`(.+?)`")
)

// releaseNotes is the version's CHANGELOG.md section, a light Markdown
// subset: paragraphs (headings) and lists.
func (a *App) releaseNotes(s stx, text string) {
	c, p := s.c, s.p
	type block struct {
		list  bool
		lines []string
	}
	var blocks []*block
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimRight(raw, " \t\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if m := noteItem.FindStringSubmatch(line); m != nil {
			if n := len(blocks); n > 0 && blocks[n-1].list {
				blocks[n-1].lines = append(blocks[n-1].lines, m[1])
			} else {
				blocks = append(blocks, &block{true, []string{m[1]}})
			}
			continue
		}
		blocks = append(blocks, &block{false, []string{noteHead.ReplaceAllString(line, "")}})
	}
	inline := func(s string) string { return noteCode.ReplaceAllString(noteBold.ReplaceAllString(s, "$1"), "$1") }
	ui.Scroll(c).Margin(8, 0, 0, 0).MaxHeight(220).Children(func() {
		ui.Column(c).AlignItems(ui.Stretch).Selectable().Children(func() {
			for i, b := range blocks {
				if !b.list {
					Txt(c.Key(i), inline(b.lines[0]), Fs, p.Text).FontWeight(500).LineHeight(1.6).Margin(6, 0, 2, 0)
					continue
				}
				for j, l := range b.lines {
					ui.Row(c.Key(fmt.Sprintf("%d-%d", i, j))).Gap(8).Padding(0, 0, 0, 8).AlignItems(ui.Start).Children(func() {
						Txt(c, "•", Fs, p.Text2).LineHeight(1.6)
						Txt(c, inline(l), Fs, p.Text2).LineHeight(1.6).Grow(1).MinWidth(0)
					})
				}
			}
		})
	})
}
