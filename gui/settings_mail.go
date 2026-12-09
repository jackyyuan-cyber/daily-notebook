package gui

import (
	"context"
	"strings"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// Settings → 邮件: the person's Google OAuth client, the Gmail accounts
// connected with it, and when and with which model the mail is sorted
// (mail.go in package main keeps them).

type mailPane struct {
	id, secret, at, model string
	daily                 bool
	busy                  bool
	err                   string
}

// mailConnect is a sign-in waiting in the browser. It outlives the
// settings dialog, which may be closed while the person is at Google's page.
type mailConnect struct {
	cancel context.CancelFunc
	err    string
}

// mailConsoleURL is where a Google Cloud project's OAuth clients are made.
const mailConsoleURL = "https://console.cloud.google.com/apis/credentials"

func (a *App) mailAccounts() []store.MailAccount {
	if a.Store == nil {
		return nil
	}
	return Load(a, "mail-accounts", a.Store.ListMailAccounts)
}

// connectMail signs another Gmail account in, in the browser.
func (a *App) connectMail() {
	api := a.mailAPI()
	mc := Local(a, "mail-connect", func() *mailConnect { return &mailConnect{} })
	if api == nil || mc.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	mc.cancel, mc.err = cancel, ""
	go func() {
		email, err := api.Connect(ctx)
		gaveUp := ctx.Err() != nil
		cancel()
		a.Update(func() {
			mc.cancel = nil
			switch {
			case gaveUp:
			case err != nil:
				mc.err = err.Error()
			default:
				a.Toast("已连接 " + email)
			}
		})
	}()
}

func (a *App) mailPane(s stx, st *settingsUI) {
	c, p := s.c, s.p
	api := a.mailAPI()
	if api == nil {
		s.unavailable("邮件仅在桌面应用中可用")
		return
	}
	status := api.Status()
	if !status.Ready {
		s.body(func() {})
		return
	}
	if st.mail == nil {
		st.mail = &mailPane{id: status.ClientID, at: status.At, model: status.Model, daily: status.Daily}
	}
	mp := st.mail
	mc := Local(a, "mail-connect", func() *mailConnect { return &mailConnect{} })
	setup := MailSetup{
		ClientID: strings.TrimSpace(mp.id), ClientSecret: strings.TrimSpace(mp.secret),
		Daily: mp.daily, At: strings.TrimSpace(mp.at), Model: strings.TrimSpace(mp.model),
	}
	changed := setup.ClientID != status.ClientID || setup.ClientSecret != "" || setup.Daily != status.Daily ||
		setup.At != status.At || setup.Model != status.Model
	ready := !mp.busy && changed
	save := func() {
		if !ready {
			return
		}
		mp.busy, mp.err = true, ""
		// Off the window's thread: the Keychain may ask.
		go func() {
			ns, err := api.Configure(setup)
			a.Update(func() {
				mp.busy = false
				if err != nil {
					mp.err = err.Error()
					return
				}
				mp.id, mp.secret, mp.at, mp.model, mp.daily = ns.ClientID, "", ns.At, ns.Model, ns.Daily
				a.Toast("已保存")
			})
		}()
	}
	hasClient := status.ClientID != "" && status.HasSecret
	accts := a.mailAccounts()

	s.body(func() {
		s.group("Google 客户端", true)
		ui.Row(c).Gap(12).AlignItems(ui.Start).Margin(4, 0, 0, 0).Children(func() {
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
				s.label("客户端 ID", "")
				if s.field(&mp.id, fieldOpt{mono: true, placeholder: "….apps.googleusercontent.com", label: "客户端 ID"}).Submitted() {
					save()
				}
			})
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
				s.label("客户端密钥", "")
				hold := "GOCSPX-…"
				if status.HasSecret {
					hold = "已保存在钥匙串，留空不修改"
				}
				if s.field(&mp.secret, fieldOpt{mono: true, password: true, placeholder: hold, label: "客户端密钥"}).Submitted() {
					save()
				}
			})
		})
		ui.Row(c).Gap(8).AlignItems(ui.Start).Margin(8, 0, 0, 0).Children(func() {
			s.hint("在自己的 Google Cloud 项目里启用 Gmail API，建一个「桌面应用」类型的 OAuth 客户端，并把应用发布为正式版，否则登录 7 天后失效").
				Margin(0).Grow(1).MinWidth(0)
			if s.linkBtn("打开 Google Cloud", false) {
				c.OpenURL(mailConsoleURL)
			}
		})

		s.group("邮箱", false)
		if len(accts) > 0 {
			ui.Column(c).Margin(4, 0, 0, 0).Padding(4).Radius(RadiusLg).Background(p.Surface2).AlignItems(ui.Stretch).Children(func() {
				for _, acct := range accts {
					a.mailAccountRow(s, api, acct)
				}
			})
		}
		ui.Row(c).Gap(12).AlignItems(ui.Center).Margin(8, 0, 0, 0).Children(func() {
			waiting := mc.cancel != nil || status.Connecting
			if s.button("连接 Gmail 账号", "plus", btnOpt{disabled: !hasClient || waiting, spin: waiting}) {
				a.connectMail()
			}
			switch {
			case waiting:
				Txt(c, "在浏览器里完成登录", FsSm, p.Text3)
				if mc.cancel != nil && s.linkBtn("取消", false) {
					mc.cancel()
				}
			case !hasClient:
				Txt(c, "先保存 Google 客户端", FsSm, p.Text3)
			case mc.err != "":
				Txt(c, mc.err, FsSm, p.Red).Grow(1).MinWidth(0).LineHeight(1.5).Selectable()
			}
		})

		s.group("整理", false)
		ui.Column(c).Gap(12).Margin(4, 0, 0, 0).AlignItems(ui.Stretch).Children(func() {
			ui.Row(c).Gap(12).AlignItems(ui.Center).MinHeight(CtlLg).Children(func() {
				Txt(c, "每天自动整理", Fs, p.Text).Grow(1)
				if mp.daily {
					ui.Row(c).Width(72).Shrink(0).Children(func() {
						if s.field(&mp.at, fieldOpt{mono: true, placeholder: "08:00", label: "整理时间"}).Submitted() {
							save()
						}
					})
				}
				s.toggle(&mp.daily, "每天自动整理", false)
			})
			ui.Column(c).AlignItems(ui.Stretch).Children(func() {
				s.label("模型", "可选")
				if s.field(&mp.model, fieldOpt{mono: true, placeholder: "与 AI 助手相同", label: "模型"}).Submitted() {
					save()
				}
			})
			if !status.ModelReady {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					Txt(c, "还没有设置模型服务", FsSm, p.Amber)
					if s.linkBtn("设置 AI 助手", false) {
						a.Settings = "assistant"
					}
				})
			}
			s.hint("整理时，新邮件的发件人、标题和开头会发送到「AI 助手」所选的模型服务，账单还会发送正文。应用只能读取邮件，不能修改或发送").Margin(-4, 0, 0, 0)
		})
		if mp.err != "" {
			s.formError(mp.err, nil, "")
		}
		s.actions(nil, func() {
			if s.button("保存", "", btnOpt{kind: btnPrimary, spin: mp.busy, disabled: !ready}) {
				save()
			}
		})
	})
}

// mailAccountRow is a connected account: its address, when it was last
// read or why that failed, and 移除.
func (a *App) mailAccountRow(s stx, api MailAPI, acct store.MailAccount) {
	c, p := s.c, s.p
	ui.Row(c.Key(acct.ID)).MinHeight(40).Gap(12).Padding(4, 4, 4, 12).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, Icon("mail")).Size(15, 15).TextColor(p.Text3).Shrink(0)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).AlignItems(ui.Stretch).Children(func() {
			Txt(c, acct.Email, Fs, p.Text).SingleLine().Selectable()
			switch {
			case acct.LastError != "":
				Txt(c, acct.LastError, FsSm, p.Red).LineHeight(1.5)
			case acct.SyncedAt != nil:
				Txt(c, "读取于 "+relTime(*acct.SyncedAt), FsSm, p.Text3)
			}
		})
		if s.button("移除", "", btnOpt{kind: btnDanger, small: true}) {
			id, email := acct.ID, acct.Email
			a.sure("移除 "+email+"？", "这台 Mac 上它的令牌和整理结果会删除，Gmail 里的邮件不受影响。", "移除", func() {
				go func() {
					err := api.Remove(id)
					a.Update(func() {
						if err != nil {
							a.Toast(err.Error())
							return
						}
						a.Toast("已移除 " + email)
					})
				}()
			})
		}
	})
}
