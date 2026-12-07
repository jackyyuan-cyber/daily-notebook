package gui

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// Settings → AI 助手: the note assistant's API key, model and API address
// (assistant.go in package main keeps them).

type assistantPane struct {
	key, model, base string
	busy             bool
	err              string
}

func (a *App) assistantPane(s stx, st *settingsUI) {
	c := s.c
	api := a.assistantAPI()
	if api == nil {
		s.unavailable("AI 助手仅在桌面应用中可用")
		return
	}
	status := api.Status()
	if !status.Ready {
		s.body(func() {})
		return
	}
	if st.assistant == nil {
		st.assistant = &assistantPane{model: status.Model, base: status.BaseURL}
	}
	ap := st.assistant
	key, model, base := strings.TrimSpace(ap.key), strings.TrimSpace(ap.model), strings.TrimSpace(ap.base)
	changed := key != "" || base != status.BaseURL || (model != status.Model && model != "")
	ready := !ap.busy && changed && (status.Configured || key != "")
	// run saves or removes off the window's thread: the Keychain may ask.
	run := func(done string, do func() (AssistantStatus, error)) {
		ap.busy, ap.err = true, ""
		go func() {
			ns, err := do()
			a.Update(func() {
				ap.busy = false
				if err != nil {
					ap.err = err.Error()
					return
				}
				ap.key, ap.model, ap.base = "", ns.Model, ns.BaseURL
				a.Toast(done)
			})
		}()
	}
	save := func() {
		if ready {
			run("已保存", func() (AssistantStatus, error) {
				return api.Configure(AssistantSetup{APIKey: key, Model: model, BaseURL: base})
			})
		}
	}
	s.body(func() {
		ui.Column(c).Gap(12).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).AlignItems(ui.Stretch).Children(func() {
				s.label("API 密钥", "")
				hold := "sk-ant-…"
				if status.Configured {
					hold = "已保存在钥匙串，留空不修改"
				}
				if s.field(&ap.key, fieldOpt{mono: true, password: true, placeholder: hold, label: "API 密钥"}).Submitted() {
					save()
				}
			})
			ui.Column(c).AlignItems(ui.Stretch).Children(func() {
				s.label("模型", "")
				if s.field(&ap.model, fieldOpt{mono: true, placeholder: status.Model, label: "模型"}).Submitted() {
					save()
				}
			})
			ui.Column(c).AlignItems(ui.Stretch).Children(func() {
				s.label("API 地址", "可选")
				if s.field(&ap.base, fieldOpt{mono: true, placeholder: "https://api.anthropic.com", label: "API 地址"}).Submitted() {
					save()
				}
			})
			s.hint("提问时，打开的笔记和助手查阅的其他内容会发送到模型服务。密钥只存在本机钥匙串").Margin(-4, 0, 0, 0)
		})
		if ap.err != "" {
			s.formError(ap.err, nil, "")
		}
		s.actions(func() {
			if status.Configured && s.button("移除密钥", "", btnOpt{kind: btnDanger, disabled: ap.busy}) {
				st.confirm.ask("从钥匙串移除 API 密钥？", "移除", func() { run("已移除密钥", api.RemoveKey) })
			}
		}, func() {
			if s.button("保存", "", btnOpt{kind: btnPrimary, spin: ap.busy, disabled: !ready}) {
				save()
			}
		})
	})
}
