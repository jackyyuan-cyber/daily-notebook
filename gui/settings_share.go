package gui

import (
	"strings"
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// Settings → 分享 (SharePane.tsx): the share server, and every shared note.

// shareConf holds the share server's settings, read once off the main
// thread (the first read may ask the Keychain).
type shareConf struct {
	loading, loaded bool
	s               ShareSettings
}

// shareSettings returns the share server's settings, nil until read.
func (a *App) shareSettings() *ShareSettings {
	sc := Local(a, "share-settings", func() *shareConf { return &shareConf{} })
	svc := a.shareSvc()
	if svc == nil {
		return nil
	}
	if !sc.loaded && !sc.loading {
		sc.loading = true
		go func() {
			s := svc.Settings()
			a.Update(func() { sc.s, sc.loaded, sc.loading = s, true, false })
		}()
	}
	if !sc.loaded {
		return nil
	}
	return &sc.s
}

func (a *App) setShareSettings(s ShareSettings) {
	sc := Local(a, "share-settings", func() *shareConf { return &shareConf{} })
	sc.s, sc.loaded = s, true
}

// shareLink is a share's link on the server, "" without a server.
func (a *App) shareLink(slug string) string {
	s := a.shareSettings()
	if s == nil || s.URL == "" || slug == "" {
		return ""
	}
	return s.URL + "/s/" + slug
}

type sharePane struct {
	editing bool
	url     string
	token   string
	busy    bool
	err     string
	formFor bool // the form's fields were filled from the settings
	acting  map[string]bool
}

func (a *App) sharePane(s stx, st *settingsUI) {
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
	if st.share == nil {
		st.share = &sharePane{acting: map[string]bool{}}
	}
	sp := st.share
	if !set.Connected || sp.editing {
		a.shareConnectForm(s, sp, *set)
		return
	}
	s.body(func() {
		s.card(true, func() {
			s.cardRow("服务器", func() { Mono(Txt(c, set.URL, FsSm, p.Text)).Grow(1).MinWidth(0) })
			s.cardText("令牌", "已保存在钥匙串")
		})
		s.hint("在笔记的「⋯ → 分享…」里公开为网页。公开的内容以明文存在服务器上，设为私有会从服务器删除")
		a.shareList(s, sp, svc)
		s.actions(func() {
			if s.button("断开", "", btnOpt{kind: btnDanger}) {
				st.confirm.ask("断开分享服务器并从钥匙串删除令牌？已公开的网页仍然在服务器上，重新连接后可以再设为私有。", "断开", func() {
					go func() {
						err := svc.Disconnect()
						a.Update(func() {
							if err != nil {
								a.Toast(err.Error())
								return
							}
							a.setShareSettings(ShareSettings{})
							sp.formFor, sp.url, sp.token = false, "", ""
						})
					}()
				})
			}
		}, func() {
			if s.button("修改设置", "", btnOpt{}) {
				sp.editing, sp.formFor = true, false
			}
		})
	})
}

func (a *App) shareList(s stx, sp *sharePane, svc ShareService) {
	c, p := s.c, s.p
	if a.Store == nil {
		return
	}
	items := Load(a, "shares", func() ([]store.ShareListItem, error) { return a.Store.ListShares() })
	busyAny := false
	ui.Column(c).Margin(24, 0, 0, 0).AlignItems(ui.Stretch).Children(func() {
		Txt(c, "已分享的笔记", FsSm, p.Text3).FontWeight(500).Margin(0, 0, 4, 0)
		shown := 0
		for _, it := range items {
			if it.Public == 0 && it.NoteState != store.NoteLive {
				continue
			}
			shown++
			it := it
			title := strings.TrimSpace(it.Title)
			if title == "" {
				if it.Kind == "journal" && it.JournalDate != nil {
					title = longDay(*it.JournalDate)
				} else {
					title = "无标题"
				}
			}
			url := a.shareLink(it.Slug)
			busy := svc.Busy(it.ID) || sp.acting[it.ID]
			busyAny = busyAny || busy
			live := it.NoteState == store.NoteLive
			ui.Row(c.Key(it.ID)).Gap(8).MinHeight(36).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
				if it.Public != 0 {
					ui.Icon(c, Icon("globe")).Size(14, 14).TextColor(p.Accent)
				} else {
					ui.Icon(c, Icon("lock")).Size(14, 14).TextColor(p.Text4)
				}
				tb := ui.ButtonBase(c).Grow(1).MinWidth(0).Justify(ui.Start)
				if live {
					tb.Tooltip("打开笔记")
				}
				tb.Children(func() {
					color := p.Text
					if tb.Hovered() && live {
						color = p.Accent
					}
					Txt(c, title, Fs, color).SingleLine().MinWidth(0)
				})
				if tb.Clicked() && live {
					a.Settings = ""
					if it.Kind == "journal" && it.JournalDate != nil {
						a.OpenJournal(*it.JournalDate, false)
					} else {
						a.OpenNote(it.ID, false)
					}
				}
				switch {
				case busy:
					ui.Spinner(c).Size(12, 12).Label("正在处理")
				case it.Public != 0 && !live:
					Txt(c, "笔记已删除，即将撤下", FsSm, p.Text3).NoWrap()
				case it.Public != 0:
					meta := "公开"
					if it.PublishedAt != nil {
						meta += " · " + relTime(*it.PublishedAt)
					}
					Txt(c, meta, FsSm, p.Text3).NoWrap()
				default:
					Txt(c, "私有", FsSm, p.Text3).NoWrap()
				}
				if it.Public != 0 && url != "" {
					if a.IconBtn(c, "copy", "复制链接", CtlSm).Clicked() {
						c.WriteClipboard(url)
						a.Toast("链接已复制")
					}
					if a.IconBtn(c, "external-link", "在浏览器打开", CtlSm).Clicked() {
						c.OpenURL(url)
					}
					if s.button("设为私有", "", btnOpt{small: true, disabled: busy}) {
						sp.acting[it.ID] = true
						go func() {
							err := svc.Unpublish(it.ID)
							a.Update(func() {
								delete(sp.acting, it.ID)
								if err != nil {
									a.Toast(err.Error())
								} else {
									a.Toast("已设为私有")
								}
								a.Changed()
							})
						}()
					}
				}
			})
		}
		if shown == 0 {
			s.hint("还没有分享过笔记")
		}
	})
	if busyAny {
		c.After(500 * time.Millisecond)
	}
}

func (a *App) shareConnectForm(s stx, sp *sharePane, set ShareSettings) {
	c := s.c
	svc := a.shareSvc()
	if !sp.formFor {
		sp.url, sp.formFor = set.URL, true
	}
	submit := func() {
		if sp.busy || strings.TrimSpace(sp.url) == "" || strings.TrimSpace(sp.token) == "" {
			return
		}
		sp.busy, sp.err = true, ""
		url, token := sp.url, sp.token
		go func() {
			ns, err := svc.Connect(url, token)
			a.Update(func() {
				sp.busy = false
				if err != nil {
					sp.err = err.Error()
					return
				}
				a.setShareSettings(ns)
				a.Toast("已连接分享服务器")
				sp.editing, sp.token = false, ""
			})
		}()
	}
	s.body(func() {
		ui.Column(c).Gap(12).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).AlignItems(ui.Stretch).Children(func() {
				s.label("服务器地址", "")
				if s.field(&sp.url, fieldOpt{mono: true, placeholder: "https://share.example.com", label: "服务器地址"}).Submitted() {
					submit()
				}
			})
			ui.Column(c).AlignItems(ui.Stretch).Children(func() {
				s.label("上传令牌", "")
				if s.field(&sp.token, fieldOpt{mono: true, password: true, label: "上传令牌"}).Submitted() {
					submit()
				}
			})
			s.hintSpans(ui.Span{Text: "服务端是项目里的 "}, s.code("cmd/share-server"), ui.Span{Text: "，部署在你自己的服务器上。令牌只存在本机钥匙串，服务器只存哈希"}).Margin(-4, 0, 0, 0)
		})
		if sp.err != "" {
			s.formError(sp.err, nil, "")
		}
		s.actions(nil, func() {
			if set.Connected && s.button("取消", "", btnOpt{}) {
				sp.editing, sp.err = false, ""
			}
			label := "连接"
			if sp.busy {
				label = "连接中…"
			}
			if s.button(label, "", btnOpt{kind: btnPrimary, spin: sp.busy,
				disabled: sp.busy || strings.TrimSpace(sp.url) == "" || strings.TrimSpace(sp.token) == ""}) {
				submit()
			}
		})
	})
}
