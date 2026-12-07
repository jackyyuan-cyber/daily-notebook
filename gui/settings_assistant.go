package gui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"daily-notebook/internal/assistant"

	"github.com/egoist/mygo/ui"
)

// Settings → AI 助手: which model service the note assistant asks
// (assistant.Providers), that service's key, address and model, a check
// that it answers, and how the assistant should answer (assistant.go in
// package main keeps them).

// assistantForm is one provider's fields as typed.
type assistantForm struct{ key, model, base string }

// assistantModels is a service's own list of models, asked for once for
// the address and key in what.
type assistantModels struct {
	what    string
	loading bool
	list    []string
	failed  bool
}

// assistantCheck is the last check and the form it was of.
type assistantCheck struct {
	what string
	ok   string
	err  string
}

type assistantPane struct {
	// provider is the one the page shows; saving makes it the one in use.
	provider string
	forms    map[string]*assistantForm
	effort   string
	// instructions are the person's own for the answers.
	instructions string

	busy     bool
	err      string
	checking bool
	check    assistantCheck
	models   map[string]*assistantModels
}

// effortAuto stands for no effort named, which a segment cannot be.
const effortAuto = "auto"

var effortOpts = []segOpt{
	{value: effortAuto, label: "默认", tip: "由模型服务决定"},
	{value: "low", label: "快"},
	{value: "medium", label: "均衡"},
	{value: "high", label: "深入"},
}

// form is the fields of a provider, from what was saved until typed in.
func (ap *assistantPane) form(id string, status AssistantStatus) *assistantForm {
	f := ap.forms[id]
	if f == nil {
		saved := status.Saved[id]
		f = &assistantForm{model: saved.Model, base: saved.BaseURL}
		ap.forms[id] = f
	}
	return f
}

func (a *App) assistantPane(s stx, st *settingsUI) {
	c, p := s.c, s.p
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
		st.assistant = &assistantPane{
			provider: status.Provider, forms: map[string]*assistantForm{}, models: map[string]*assistantModels{},
			effort: status.Effort, instructions: status.Instructions,
		}
	}
	ap := st.assistant
	prov, ok := assistant.ProviderByID(ap.provider)
	if !ok {
		prov, _ = assistant.ProviderByID("")
		ap.provider = prov.ID
	}
	f := ap.form(prov.ID, status)
	saved := status.Saved[prov.ID]
	setup := AssistantSetup{
		Provider: prov.ID, APIKey: strings.TrimSpace(f.key), Model: strings.TrimSpace(f.model), BaseURL: strings.TrimSpace(f.base),
		Effort: ap.effort, Instructions: strings.TrimSpace(ap.instructions),
	}
	// what names the form as it stands: a check or a list of models is of
	// one, and stale for another.
	reach := setup.Provider + "\n" + setup.BaseURL + "\n" + setup.APIKey
	what := reach + "\n" + setup.Model + "\n" + setup.Effort + "\n" + setup.Instructions
	changed := prov.ID != status.Provider || setup.APIKey != "" || setup.Model != saved.Model || setup.BaseURL != saved.BaseURL ||
		setup.Effort != status.Effort || setup.Instructions != status.Instructions
	ready := !ap.busy && changed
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
				// The fields show what was saved: the key's is empty again.
				ap.forms = map[string]*assistantForm{}
				ap.effort, ap.instructions = ns.Effort, ns.Instructions
				if ap.check.what == what {
					ap.check = assistantCheck{}
				}
				a.Toast(done)
			})
		}()
	}
	save := func() {
		if ready {
			run("已保存", func() (AssistantStatus, error) { return api.Configure(setup) })
		}
	}
	check := func() {
		ap.checking, ap.check = true, assistantCheck{}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			got, err := api.Check(ctx, setup)
			// Read now: the window's thread runs the update after cancel.
			late := ctx.Err() != nil
			a.Update(func() {
				ap.checking = false
				ap.check = assistantCheck{what: what}
				switch {
				case late:
					ap.check.err = "等了 45 秒没有回应"
				case err != nil:
					ap.check.err = err.Error()
				default:
					ap.check.ok = fmt.Sprintf("连接正常 · %s · %.1f 秒", got.Model, got.Took.Seconds())
				}
			})
		}()
	}
	// The service's own models, asked for when the field is first entered
	// with a way to reach the service.
	listed := ap.models[prov.ID]
	list := func() {
		if listed != nil && listed.what == reach {
			return
		}
		if setup.APIKey == "" && !saved.HasKey && !prov.KeyOptional {
			return
		}
		if prov.Protocol == assistant.Chat && setup.BaseURL == "" && prov.BaseURL == "" {
			return
		}
		m := &assistantModels{what: reach, loading: true}
		ap.models[prov.ID] = m
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			ids, err := api.Models(ctx, setup)
			a.Update(func() { m.loading, m.list, m.failed = false, ids, err != nil })
		}()
	}
	suggest := prov.Models
	if listed != nil && listed.what == reach && len(listed.list) > 0 {
		suggest = listed.list
	}

	// pair is two fields side by side, each half the page.
	pair := func(left, right func()) {
		ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Stretch).Children(left)
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Stretch).Children(right)
		})
	}
	s.body(func() {
		ui.Column(c).Gap(12).AlignItems(ui.Stretch).Children(func() {
			pair(func() {
				s.label("服务商", "")
				names := make([]string, len(assistant.Providers))
				name := prov.Name
				for i, x := range assistant.Providers {
					names[i] = x.Name
				}
				if ui.Select(c.Key("provider"), &name, names).FillWidth().Height(CtlLg).Label("服务商").Changed() {
					for _, x := range assistant.Providers {
						if x.Name == name {
							ap.provider, ap.err = x.ID, ""
						}
					}
				}
			}, func() {
				opt, hold := "可选", prov.BaseURL
				switch {
				case prov.Protocol == assistant.Claude:
					hold = "https://api.anthropic.com"
				case prov.BaseURL == "":
					opt, hold = "", "https://…/v1"
				}
				s.label("API 地址", opt)
				if s.field(&f.base, fieldOpt{mono: true, placeholder: hold, label: "API 地址"}).Submitted() {
					save()
				}
			})
			pair(func() {
				opt, hold := "", "sk-…"
				switch {
				case saved.HasKey:
					hold = "已保存在钥匙串，留空不修改"
				case prov.KeyOptional:
					opt, hold = "可选", "不要密钥的服务留空"
				}
				s.label("API 密钥", opt)
				if s.field(&f.key, fieldOpt{mono: true, password: true, placeholder: hold, label: "API 密钥"}).Submitted() {
					save()
				}
			}, func() {
				s.label("模型", "")
				hold := "选择或输入模型名"
				if prov.Protocol == assistant.Claude {
					hold = assistant.DefaultModel
				}
				in := s.suggestField("model:"+prov.ID, &f.model, suggest, fieldOpt{mono: true, placeholder: hold, label: "模型"})
				if in.Focused() {
					list()
				}
				if in.Submitted() {
					save()
				}
				if len(suggest) == 0 && listed != nil && listed.what == reach && listed.failed {
					s.hint("没取到模型列表，可以直接输入").Margin(4, 0, 0, 0)
				}
			})
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				if s.button("测试连接", "", btnOpt{spin: ap.checking, disabled: ap.checking}) {
					check()
				}
				switch {
				case ap.checking:
					Txt(c, "正在问模型…", FsSm, p.Text3)
				case ap.check.what != what:
				case ap.check.ok != "":
					ui.Icon(c, Icon("check")).Size(14, 14).TextColor(p.Green).Shrink(0)
					Txt(c, ap.check.ok, FsSm, p.Text2).Grow(1).MinWidth(0)
				default:
					Txt(c, ap.check.err, FsSm, p.Red).Grow(1).MinWidth(0).LineHeight(1.5).Selectable()
				}
			})
		})

		s.group("回答", false)
		ui.Column(c).Gap(12).Margin(4, 0, 0, 0).AlignItems(ui.Stretch).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				Txt(c, "思考深度", FsSm, p.Text2).FontWeight(500)
				ui.Spacer(c)
				value := ap.effort
				if value == "" {
					value = effortAuto
				}
				switch v := s.seg("effort", value, effortOpts, false); v {
				case "":
				case effortAuto:
					ap.effort = ""
				default:
					ap.effort = v
				}
			})
			ui.Column(c).AlignItems(ui.Stretch).Children(func() {
				s.label("自定义指令", "可选")
				in := ui.TextAreaBase(c.Key("instructions"), &ap.instructions).Lines(2, 6).Padding(6, 8).Radius(Radius).
					Border(1, p.BorderStrong).Background(p.BgMain).FontSize(Fs).TextColor(p.Text).LineHeight(1.5).FocusRing(false).
					Placeholder("例如：回答用要点列表；引用笔记原文时标出处").PlaceholderColor(p.Text4).Label("自定义指令")
				if in.Focused() {
					in.Border(1, p.Accent).Shadow(0, 0, 0, 2, p.AccentLine)
				}
			})
			s.hint("提问时，打开的笔记和助手查阅的其他内容会发送到所选的模型服务。密钥只存在本机钥匙串").Margin(-4, 0, 0, 0)
		})
		if ap.err != "" {
			s.formError(ap.err, nil, "")
		}
		s.actions(func() {
			if saved.HasKey && s.button("移除密钥", "", btnOpt{kind: btnDanger, disabled: ap.busy}) {
				id, name := prov.ID, prov.Name
				st.confirm.ask("从钥匙串移除 "+name+" 的 API 密钥？", "移除", func() {
					run("已移除密钥", func() (AssistantStatus, error) { return api.RemoveKey(id) })
				})
			}
		}, func() {
			if s.button("保存", "", btnOpt{kind: btnPrimary, spin: ap.busy, disabled: !ready}) {
				save()
			}
		})
	})
}
