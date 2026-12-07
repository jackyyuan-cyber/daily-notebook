package gui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"

	"github.com/egoist/mygo/ui"
)

// The security pages under Settings → 同步 (SecurityPanels.tsx): the move to
// end-to-end encryption, the change of its password, and the security check.

// keyWizard is the encryption wizard, or with rekey the change of its
// password: a form, the upload to a new location, its verification, and
// the deletion of the old copy.
type keyWizard struct {
	rekey      bool
	step       string // form, migrating, verifying, verified, failed, purging, done
	cur        string
	pw, pw2    string
	understood bool
	err        string
	total      int64
	check      *encCheck
	purged     int
	oldPlace   string
}

// encCheck is verifyEncryption's answer: the new location against this device.
type encCheck struct {
	ok                       bool
	localRecords, localFiles int64
	records, files, sampled  int
	problems                 []string
}

func jsLen(s string) int { return len(utf16.Encode([]rune(s))) }

func (a *App) keyWizardView(s stx, st *settingsUI, sp *syncPane, rekey bool) {
	c, p := s.c, s.p
	w := sp.enc
	if rekey {
		w = sp.rk
	}
	if w == nil {
		w = &keyWizard{rekey: rekey, step: "form", oldPlace: sp.settings.OldPrefix}
		if rekey {
			sp.rk = w
		} else {
			sp.enc = w
		}
		// Resuming after the switch (dialog reopened): straight to verification.
		if !rekey && sp.settings.PlainLeft || rekey && sp.settings.OldLeft {
			a.verifyEncryption(sp, w)
		}
	}
	cs := sp.settings
	labels := []string{"设置密码", "加密上传", "校验", "删除明文"}
	if rekey {
		labels = []string{"新密码", "重新加密上传", "校验", "删除旧数据"}
	}
	in := func(steps ...string) bool {
		for _, x := range steps {
			if w.step == x {
				return true
			}
		}
		return false
	}
	s.body(func() {
		if s.backLink() {
			sp.view = ""
		}
		s.steps(labels, func(i int) string {
			switch i {
			case 0:
				if in("form") {
					return "on"
				}
				return "done"
			case 1:
				if in("migrating") {
					return "on"
				}
				if in("form") {
					return ""
				}
				return "done"
			case 2:
				if in("verifying") {
					return "on"
				}
				if in("verified", "purging", "done") {
					return "done"
				}
			case 3:
				if in("purging") {
					return "on"
				}
				if in("done") {
					return "done"
				}
			}
			return ""
		})

		switch w.step {
		case "form":
			a.keyForm(s, sp, w)
		case "migrating":
			title := "正在加密并上传"
			if rekey {
				title = "正在用新密码加密并上传"
			}
			pushed := 0
			if a.Sync != nil {
				pushed = a.Sync.State().Pushed
			}
			sub := fmt.Sprintf("已上传 %d", pushed)
			prog := -1.0
			if w.total > 0 {
				sub += fmt.Sprintf(" / 约 %d", w.total)
				prog = float64(pushed) / float64(w.total)
			}
			s.wizardState(title, sub+" 条，请保持应用打开", prog)
		case "verifying":
			sub := "核对数量，并抽样确认全部是密文且能解开"
			if rekey {
				sub = "核对数量，并抽样确认全部是密文且能用新密码解开"
			}
			s.wizardState("正在校验新位置", sub, -1)
		}

		if w.check != nil && in("verified", "failed", "purging", "done") {
			k := w.check
			s.card(false, func() {
				if rekey {
					s.cardText("新位置", placeName(cs.Prefix))
				}
				s.cardText("记录", fmt.Sprintf("云端 %d / 本机 %d", k.records, k.localRecords))
				s.cardText("文件", fmt.Sprintf("云端 %d / 本机 %d", k.files, k.localFiles))
				sampled := fmt.Sprintf("%d 个对象", k.sampled)
				if len(k.problems) == 0 {
					if rekey {
						sampled += "：全部是密文，且能用新密码解开"
					} else {
						sampled += "：全部是密文，且能正确解密"
					}
				}
				s.cardText("抽样", sampled)
			})
		}

		switch w.step {
		case "failed":
			msg := w.err
			if msg == "" {
				msg = "校验没有通过："
			}
			var lines []string
			if w.check != nil {
				lines = w.check.problems
			}
			note := "明文位置没有删除，可以稍后重新校验"
			if rekey {
				note = "新密码已经生效，旧位置没有删除，可以稍后重新校验"
			}
			s.formError(msg, lines, note)
			s.actions(nil, func() {
				if s.button("重新校验", "", btnOpt{kind: btnPrimary}) {
					a.verifyEncryption(sp, w)
				}
			})
		case "verified":
			text := "校验通过。旧位置「" + orRoot(cs.PlainPrefix) + "」还有明文副本"
			if rekey {
				text = "校验通过。旧位置「" + placeName(w.oldPlace) + "」还有用旧密码加密的数据"
			}
			s.notice(false, false, "shield-check", text, "", nil)
			if w.err != "" {
				s.formError(w.err, nil, "")
			}
			s.actions(nil, func() {
				if s.button("重新校验", "", btnOpt{}) {
					a.verifyEncryption(sp, w)
				}
				purge := "删除明文副本"
				q := "删除旧位置「" + orRoot(cs.PlainPrefix) + "」里的全部明文数据？此操作不可撤销。"
				if rekey {
					purge = "删除旧数据"
					q = "删除旧位置「" + placeName(w.oldPlace) + "」里用旧密码加密的数据？此操作不可撤销。"
				}
				if s.button(purge, "", btnOpt{kind: btnFill}) {
					st.confirm.ask(q, purge, func() { a.purgeOldCopy(sp, w) })
				}
			})
		case "purging":
			if rekey {
				s.wizardState("正在删除旧数据", "只删除本应用写入的数据（sync.json、data/、files/），并留下指向新位置的记录", -1)
			} else {
				s.wizardState("正在删除明文副本", "只删除本应用写入的数据（sync.json、data/、files/）", -1)
			}
		case "done":
			text := fmt.Sprintf("已删除 %d 个明文对象，云端现在只有密文", w.purged)
			if rekey {
				text = fmt.Sprintf("已删除 %d 个旧对象。其他设备下次同步时会提示输入新密码", w.purged)
			}
			s.notice(false, false, "check", text, "", nil)
		}
		_, _ = c, p
	})
}

func orRoot(s string) string {
	if s == "" {
		return "根目录"
	}
	return s
}

func (a *App) keyForm(s stx, sp *syncPane, w *keyWizard) {
	c, p := s.c, s.p
	valid := jsLen(w.pw) >= 8 && w.pw == w.pw2 && w.understood
	if w.rekey {
		valid = valid && w.cur != "" && w.pw != w.cur
	}
	submit := func() {
		if valid {
			a.startKeyWizard(sp, w)
		}
	}
	ui.Column(c).Gap(12).AlignItems(ui.Stretch).Children(func() {
		if w.rekey {
			s.hint("所有数据用新密码重新加密后上传到新位置。当前位置「" + placeName(sp.settings.Prefix) + "」先保留，校验通过后由你确认删除。已被下载过的旧密文仍能用旧密码解开").Margin(0)
			ui.Column(c).AlignItems(ui.Stretch).Children(func() {
				s.label("当前加密密码", "")
				if s.field(&w.cur, fieldOpt{password: true, autoFocus: true, label: "当前加密密码"}).Submitted() {
					submit()
				}
			})
		} else {
			name := "根目录"
			if sp.settings.Prefix != "" {
				name = strings.TrimSuffix(sp.settings.Prefix, "/")
			}
			s.hint("所有数据在本机加密后上传到新位置「" + name + "-enc」。原位置「" + name + "」先保留，校验通过后由你确认删除").Margin(0)
		}
		ui.Column(c).AlignItems(ui.Stretch).Children(func() {
			l := "加密密码（至少 8 位）"
			if w.rekey {
				l = "新密码（至少 8 位）"
			}
			s.label(l, "")
			if s.field(&w.pw, fieldOpt{password: true, autoFocus: !w.rekey, label: l}).Submitted() {
				submit()
			}
		})
		ui.Column(c).AlignItems(ui.Stretch).Children(func() {
			l := "再输入一次"
			if w.rekey {
				l = "再输入一次新密码"
			}
			s.label(l, "")
			if s.field(&w.pw2, fieldOpt{password: true, label: l}).Submitted() {
				submit()
			}
			if w.pw2 != "" && w.pw != w.pw2 {
				s.hintError("两次输入不一致").Margin(8, 0, 0, 0)
			}
			if w.rekey && w.pw != "" && w.pw == w.cur {
				s.hintError("新密码和当前密码相同").Margin(8, 0, 0, 0)
			}
		})
		text := "我知道：忘记这个密码，云端数据将无法恢复（本机数据不受影响）"
		if w.rekey {
			text = "我知道：其他设备要输入新密码才能继续同步；忘记新密码，云端数据将无法恢复（本机数据不受影响）"
		}
		ui.Checkbox(c, &w.understood, text).FontSize(Fs).TextColor(p.Text2).LineHeight(1.5)
	})
	if w.err != "" {
		s.formError(w.err, nil, "")
	}
	s.actions(nil, func() {
		label := "开始加密"
		if w.rekey {
			label = "修改密码"
		}
		if s.button(label, "", btnOpt{kind: btnPrimary, disabled: !valid}) {
			submit()
		}
	})
}

// startKeyWizard moves sync to the new location (enableEncryption or
// changePassphrase of src/sync/service.ts), uploads everything, then verifies.
func (a *App) startKeyWizard(sp *syncPane, w *keyWizard) {
	cloud := a.cloudAPI()
	w.err = ""
	if a.Store != nil {
		if n, err := a.Store.SyncCounts(); err == nil {
			w.total = n.Records
		}
	}
	w.step = "migrating"
	cur, pw := w.cur, w.pw
	go func() {
		var s CloudSettings
		var err error
		if w.rekey {
			s, err = cloud.ChangePassphrase(context.Background(), cur, pw)
		} else {
			s, err = cloud.EnableEncryption(context.Background(), pw)
		}
		if err == nil {
			a.Update(func() {
				sp.settings = s
				if w.rekey {
					w.oldPlace = s.OldPrefix
				}
			})
			if st := a.waitSync(true); st.Status == "error" {
				err = errors.New(orDefault(st.Error, "同步失败"))
			}
		}
		if err == nil {
			a.Update(func() { a.verifyEncryption(sp, w) })
			return
		}
		latest, _ := cloud.Settings()
		a.Update(func() {
			w.err = err.Error()
			sp.settings = latest
			switch {
			case w.rekey && latest.OldLeft, !w.rekey && latest.Encrypted:
				// After the switch the upload continues with the next sync
				// and can be verified again.
				w.step = "failed"
			default:
				w.step = "form"
			}
		})
	}()
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// verifyEncryption compares the encrypted location with this device and
// samples its content.
func (a *App) verifyEncryption(sp *syncPane, w *keyWizard) {
	cloud := a.cloudAPI()
	w.step, w.err = "verifying", ""
	go func() {
		var local struct{ Records, Files int64 }
		if a.Store != nil {
			if n, err := a.Store.SyncCounts(); err == nil {
				local.Records, local.Files = n.Records, n.Files
			}
		}
		r, err := cloud.Verify(context.Background())
		a.Update(func() {
			if err != nil {
				w.err, w.step = err.Error(), "failed"
				return
			}
			k := &encCheck{localRecords: local.Records, localFiles: local.Files, records: r.Records, files: r.Files, sampled: r.Sampled}
			k.problems = append(k.problems, r.Problems...)
			if int64(r.Records) < local.Records {
				k.problems = append(k.problems, fmt.Sprintf("云端记录 %d 条，少于本机的 %d 条", r.Records, local.Records))
			}
			if int64(r.Files) < local.Files {
				k.problems = append(k.problems, fmt.Sprintf("云端文件 %d 个，少于本机的 %d 个", r.Files, local.Files))
			}
			k.ok = len(k.problems) == 0
			w.check = k
			if k.ok {
				w.step = "verified"
			} else {
				w.step = "failed"
			}
		})
	}()
}

// purgeOldCopy deletes the plaintext location, or the one sealed with the
// old password.
func (a *App) purgeOldCopy(sp *syncPane, w *keyWizard) {
	cloud := a.cloudAPI()
	w.step = "purging"
	go func() {
		var n int
		var err error
		if w.rekey {
			n, err = cloud.PurgeOldLocation(context.Background())
		} else {
			n, err = cloud.PurgePlaintext(context.Background())
		}
		latest, lerr := cloud.Settings()
		a.Update(func() {
			if lerr == nil {
				sp.settings = latest
			}
			if err != nil {
				w.err, w.step = err.Error(), "verified"
				return
			}
			w.purged, w.step = n, "done"
		})
	}()
}

// ---------- Security check ----------

type securityCheck struct {
	running bool
	items   []CloudCheckItem
	err     string
}

var checkIcons = map[string]string{"ok": "shield-check", "warn": "triangle-exclamation-point", "fail": "circle-x", "info": "info"}

func (a *App) runSecurityCheck(k *securityCheck) {
	cloud := a.cloudAPI()
	k.running, k.items, k.err = true, nil, ""
	go func() {
		items, err := cloud.SecurityCheck(context.Background())
		a.Update(func() {
			k.running = false
			if err != nil {
				k.err = err.Error()
				return
			}
			if items == nil {
				items = []CloudCheckItem{}
			}
			k.items = items
		})
	}()
}

func (a *App) securityCheckView(s stx, st *settingsUI, sp *syncPane) {
	c, p := s.c, s.p
	if sp.chk == nil {
		sp.chk = &securityCheck{}
		a.runSecurityCheck(sp.chk)
	}
	k := sp.chk
	s.body(func() {
		if s.backLink() {
			sp.view = ""
		}
		if k.items == nil && k.err == "" {
			s.wizardState("正在检查", "以匿名身份访问存储桶，并读取权限和本机设置，不做任何修改", -1)
		}
		if k.err != "" {
			s.formError(k.err, nil, "")
		}
		if k.items == nil {
			return
		}
		counts := map[string]int{}
		for _, i := range k.items {
			counts[i.Status]++
		}
		icon, text, color := "shield-check", "没有发现问题", p.Green
		switch {
		case counts["fail"] > 0:
			icon, text, color = "circle-exclamation-point", fmt.Sprintf("%d 项需要立即处理", counts["fail"]), p.Red
		case counts["warn"] > 0:
			icon, text, color = "triangle-exclamation-point", fmt.Sprintf("%d 项建议处理", counts["warn"]), p.Amber
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Margin(0, 0, 12, 0).Children(func() {
			ui.Icon(c, Icon(icon)).Size(14, 14).TextColor(color)
			Txt(c, text, FsMd, color).FontWeight(600)
		})
		ui.Column(c).AlignItems(ui.Stretch).BorderWidth(1, 0, 0, 0).BorderColor(p.Border).Children(func() {
			for _, it := range k.items {
				ic, ok := checkIcons[it.Status]
				if !ok {
					ic = "info"
				}
				tone := map[string]ui.Color{"ok": p.Green, "warn": p.Amber, "fail": p.Red}[it.Status]
				if tone == (ui.Color{}) {
					tone = p.Text3
				}
				ui.Row(c.Key(it.ID)).Gap(8).Padding(8, 0).AlignItems(ui.Start).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
					ui.Icon(c, Icon(ic)).Size(14, 14).TextColor(tone).Margin(2, 0, 0, 0).Shrink(0)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).AlignItems(ui.Start).Children(func() {
						Txt(c, it.Label, Fs, p.Text).FontWeight(500)
						Txt(c, it.Detail, FsSm, p.Text2).LineHeight(1.5)
						if it.ID == "encryption" && it.Status != "ok" {
							ui.Row(c).Margin(6, 0, 0, 0).Children(func() {
								if s.button("开启端到端加密…", "", btnOpt{small: true}) {
									sp.view, sp.enc = "encrypt", nil
								}
							})
						}
					})
				})
			}
		})
		s.actions(nil, func() {
			if s.button("重新检查", "", btnOpt{disabled: k.running}) {
				a.runSecurityCheck(k)
			}
		})
	})
}
