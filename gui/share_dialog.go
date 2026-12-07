package gui

import (
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// 分享 for one note or journal day (ShareDialog.tsx): public or private, the
// link, updating the page, and a fresh link that retires the old one. It
// shows while App.ShareNoteID names the note.

type shareDialog struct {
	noteID  string
	err     string
	acting  bool
	confirm confirm
}

func init() {
	registerOverlay(52, func(a *App, c *ui.Context) { a.shareDialog(c) })
}

func (a *App) shareDialog(c *ui.Context) {
	sd := Local(a, "share-dialog", func() *shareDialog { return &shareDialog{} })
	if a.ShareNoteID == "" {
		if sd.noteID != "" {
			*sd = shareDialog{}
		}
		return
	}
	if sd.noteID != a.ShareNoteID {
		*sd = shareDialog{noteID: a.ShareNoteID}
	}
	s := a.stx(c)
	close := func() { a.ShareNoteID = "" }
	open := s.modal("share-dialog", 540, 0, "分享", func() {
		s.modalHead("分享到网页", close)
		ui.Scroll(c).Shrink(1).MinHeight(0).Children(func() { a.shareDialogBody(s, sd, close) })
	})
	sd.confirm.show(c)
	if !open {
		close()
	}
}

func (a *App) shareDialogBody(s stx, sd *shareDialog, close func()) {
	c, p := s.c, s.p
	svc := a.shareSvc()
	if svc == nil {
		s.unavailable("分享仅在桌面应用中可用")
		return
	}
	set := a.shareSettings()
	if set == nil {
		s.body(func() {})
		return
	}
	if !set.Connected {
		s.body(func() {
			s.hint("分享会把笔记生成网页上传到你自己的服务器，拿到链接的人都能打开。先连接分享服务器").Margin(0)
			s.actions(nil, func() {
				if s.button("取消", "", btnOpt{}) {
					close()
				}
				if s.button("连接分享服务器…", "", btnOpt{kind: btnPrimary}) {
					close()
					a.Settings = "share"
				}
			})
		})
		return
	}
	id := sd.noteID
	var share *store.Share
	var note *store.Note
	loaded := a.Store != nil
	if loaded {
		share = Load(a, "share:"+id, func() (*store.Share, error) { return a.Store.GetShare(id) })
		note = Load(a, "share-note:"+id, func() (*store.Note, error) { return a.Store.GetNote(id) })
	}
	// The window's services outlive the frame, for the answers of goroutines.
	ws := c.Services()
	busy := svc.Busy(id) || sd.acting
	if busy {
		c.After(300 * time.Millisecond)
	}
	isPublic := share != nil && share.Public != 0
	url := ""
	if share != nil {
		url = a.shareLink(share.Slug)
	}
	stale := isPublic && note != nil && share.PublishedAt != nil && note.UpdatedAt > *share.PublishedAt

	// run does fn off the main thread, its error shown in the dialog and
	// done (on the main thread) given the link it returns.
	run := func(fn func() (string, error), done func(link string)) {
		sd.err, sd.acting = "", true
		go func() {
			link, err := fn()
			a.Update(func() {
				sd.acting = false
				if err != nil {
					sd.err = err.Error()
				} else if done != nil {
					done(link)
				}
				a.Changed()
			})
		}()
	}
	publish := func(toast string) {
		var warnings []string
		run(func() (string, error) {
			u, w, err := svc.Publish(id)
			warnings = w
			return u, err
		}, func(link string) {
			if toast != "" {
				ws.WriteClipboard(link)
				a.Toast(toast)
			}
			for _, w := range warnings {
				a.Toast(w)
			}
		})
	}

	s.body(func() {
		hint := ""
		switch {
		case isPublic:
			hint = "拿到链接的人都能打开"
		case share != nil && share.Slug != "":
			hint = "已从服务器删除"
		}
		var hintFn func()
		if hint != "" {
			hintFn = func() { s.rowHint(hint) }
		}
		s.row("谁可以查看", true, hintFn, func() {
			cur := "private"
			if isPublic {
				cur = "public"
			}
			v := s.seg("visibility", cur, []segOpt{{value: "private", label: "私有", icon: "lock"}, {value: "public", label: "公开", icon: "globe"}}, busy || !loaded)
			switch v {
			case "public":
				publish("已公开，链接已复制")
			case "private":
				run(func() (string, error) { return "", svc.Unpublish(id) }, func(string) { a.Toast("已设为私有，链接已失效") })
			}
		})

		if busy {
			ui.Row(c).Gap(6).Margin(8, 0, 0, 0).AlignItems(ui.Center).Children(func() {
				ui.Spinner(c).Size(12, 12)
				s.hint("正在处理…").Margin(0)
			})
		}

		if isPublic && url != "" {
			ui.Row(c).Gap(8).Margin(16, 0, 0, 0).AlignItems(ui.Center).Children(func() {
				link := url
				s.field(&link, fieldOpt{mono: true, readOnly: true, label: "链接"}).Grow(1).MinWidth(0)
				if s.button("", "copy", btnOpt{tip: "复制链接", square: true}) {
					c.WriteClipboard(url)
					a.Toast("链接已复制")
				}
				if s.button("", "external-link", btnOpt{tip: "在浏览器打开", square: true}) {
					c.OpenURL(url)
				}
			})
			ui.Row(c).Gap(12).Margin(8, 0, 0, 0).AlignItems(ui.Center).Children(func() {
				status := "已发布"
				if share.PublishedAt != nil {
					status = relTime(*share.PublishedAt) + " 发布"
				}
				if stale {
					status += "，之后笔记有改动"
				}
				Txt(c, status, FsSm, p.Text3).Grow(1).MinWidth(0)
				if s.linkBtn("更新网页", busy) {
					publish("")
				}
			})
			s.row("编辑后自动更新网页", false, func() { s.rowHint("停止编辑约半分钟后上传") }, func() {
				on := share.Auto != 0
				if s.toggle(&on, "编辑后自动更新网页", busy) {
					run(func() (string, error) { return "", svc.SetAutoUpdate(id, on) }, nil)
				}
			})
		}

		if sd.err != "" {
			s.formError(sd.err, nil, "")
		}

		s.notice(true, false, "triangle-exclamation-point", "公开的内容以明文存放在你的服务器上，不受同步加密保护。设为私有会立即删除，但看过的人可能已保存副本", "", nil)

		s.actions(func() {
			if share != nil && share.Slug != "" {
				if s.button("更换链接", "", btnOpt{kind: btnGhost, disabled: busy, tip: "旧链接永久失效，换成一个新链接"}) {
					sd.confirm.ask("换一个新链接？旧链接将永久失效，发给别人的旧链接都打不开了。", "更换链接", func() {
						run(func() (string, error) { return svc.Rotate(id) }, func(link string) {
							if link != "" {
								ws.WriteClipboard(link)
								a.Toast("已换成新链接，并已复制")
							} else {
								a.Toast("已换成新链接，公开后生效")
							}
						})
					})
				}
			}
		}, func() {
			if s.button("完成", "", btnOpt{kind: btnPrimary}) {
				close()
			}
		})
	})
}
