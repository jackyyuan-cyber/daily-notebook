package gui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// Settings → 同步 (SyncSettings.tsx): connect a storage, then its status,
// with the security pages (settings_security.go) under it.

var cosRegions = [][2]string{
	{"ap-beijing", "北京"},
	{"ap-shanghai", "上海"},
	{"ap-guangzhou", "广州"},
	{"ap-chengdu", "成都"},
	{"ap-chongqing", "重庆"},
	{"ap-nanjing", "南京"},
	{"ap-hongkong", "中国香港"},
	{"ap-singapore", "新加坡"},
	{"ap-tokyo", "东京"},
	{"na-siliconvalley", "硅谷"},
}

// syncPane is the page's state.
type syncPane struct {
	loading  bool
	loaded   bool
	settings CloudSettings
	loadErr  string
	editing  bool
	view     string // "", "encrypt", "rekey" or "check"

	form *syncForm
	enc  *keyWizard
	rk   *keyWizard
	chk  *securityCheck
}

// syncForm is the connect form.
type syncForm struct {
	secretID, secretKey, bucket, region, prefix, passphrase string
	busy                                                    bool
	err                                                     string
}

func (sp *syncPane) connected() bool { return sp.settings.Provider != "" }

// reload reads the cloud settings again, off the main thread (the first
// read may ask the Keychain).
func (a *App) reloadCloud(sp *syncPane, then func()) {
	cloud := a.cloudAPI()
	if cloud == nil || sp.loading {
		return
	}
	sp.loading = true
	go func() {
		s, err := cloud.Settings()
		a.Update(func() {
			first := !sp.loaded
			sp.loading, sp.loaded, sp.settings, sp.loadErr = false, true, s, errText(err)
			if first {
				sp.editing = !sp.connected()
			}
			if then != nil {
				then()
			}
		})
	}()
}

func (a *App) syncPane(s stx, st *settingsUI) {
	cloud := a.cloudAPI()
	if cloud == nil || a.Sync == nil || a.Sync.State().Status == "unavailable" {
		s.unavailable("同步仅在桌面应用中可用")
		return
	}
	if st.sync == nil {
		st.sync = &syncPane{}
		a.reloadCloud(st.sync, nil)
	}
	sp := st.sync
	if !sp.loaded {
		s.body(func() {})
		return
	}
	if sp.connected() && !sp.editing {
		switch sp.view {
		case "encrypt", "rekey":
			a.keyWizardView(s, st, sp, sp.view == "rekey")
			return
		case "check":
			a.securityCheckView(s, st, sp)
			return
		}
		a.syncSettingsStatus(s, st, sp)
		return
	}
	a.syncSetup(s, sp)
}

func (a *App) syncSettingsStatus(s stx, st *settingsUI, sp *syncPane) {
	c, p := s.c, s.p
	cs := sp.settings
	sy := a.Sync.State()
	if sy.Status == "syncing" {
		c.After(500 * time.Millisecond)
	}
	s.body(func() {
		s.card(true, func() {
			where := fmt.Sprintf("腾讯云 COS · %s（%s）", cs.Bucket, cs.Region)
			if cs.Prefix != "" {
				where += " / " + cs.Prefix
			}
			s.cardText("存储", where)
			s.cardRow("加密", func() {
				icon, text := "lock-open", "未加密"
				if cs.Encrypted {
					icon, text = "lock", "端到端加密（AES-256-GCM）"
				}
				ui.Icon(c, Icon(icon)).Size(13, 13).TextColor(p.Text)
				Txt(c, text, Fs, p.Text)
			})
			last := "尚未同步"
			switch {
			case sy.Status == "syncing":
				last = "同步中…"
				if sy.Total > 0 {
					last += fmt.Sprintf(" %d/%d", sy.Done, sy.Total)
				}
			case sy.LastSyncAt > 0:
				last = relTime(sy.LastSyncAt)
			}
			s.cardText("上次同步", last)
			if r := sy.Last; r != nil && sy.Status != "syncing" {
				v := fmt.Sprintf("上传 %d · 下载 %d", r.Pushed, r.Pulled)
				if r.Deleted > 0 {
					v += fmt.Sprintf(" · 删除 %d", r.Deleted)
				}
				if r.Conflicts > 0 {
					v += fmt.Sprintf(" · 冲突 %d（已保留副本）", r.Conflicts)
				}
				s.cardText("结果", v)
			}
		})
		if sy.Status == "error" && sy.Error != "" {
			s.formError(sy.Error, nil, "")
		}
		if cs.PlainLeft {
			place := cs.PlainPrefix
			if place == "" {
				place = "根目录"
			}
			s.notice(true, false, "triangle-exclamation-point", "旧位置「"+place+"」还有加密前的明文数据", "校验并删除…", func() { sp.view = "encrypt" })
		}
		if cs.OldLeft {
			s.notice(true, false, "triangle-exclamation-point", "旧位置「"+placeName(cs.OldPrefix)+"」还有用旧密码加密的数据", "校验并删除…", func() { sp.view = "rekey" })
		}
		ui.Row(c).Wrap().Gap(8).Margin(16, 0, 0, 0).Children(func() {
			if s.button("安全检查", "shield-check", btnOpt{}) {
				sp.view = "check"
			}
			if !cs.Encrypted && s.button("开启端到端加密…", "lock", btnOpt{}) {
				sp.view = "encrypt"
			}
			if cs.Encrypted && !cs.PlainLeft && !cs.OldLeft && s.button("修改加密密码…", "key-round", btnOpt{}) {
				sp.view = "rekey"
			}
		})
		s.hint("编辑后约 15 秒、每 5 分钟和切回窗口时自动同步")
		s.actions(func() {
			if s.button("断开", "", btnOpt{kind: btnDanger}) {
				st.confirm.ask("停止同步并从钥匙串删除密钥？本机和云端的数据都会保留。", "断开", func() { a.disconnectCloud(sp) })
			}
		}, func() {
			if s.button("修改设置", "", btnOpt{}) {
				sp.editing, sp.form = true, nil
			}
			syncing := sy.Status == "syncing"
			if s.button("立即同步", "refresh-cw", btnOpt{kind: btnPrimary, disabled: syncing, spin: syncing}) {
				a.Sync.SyncNow()
			}
		})
	})
}

func (a *App) disconnectCloud(sp *syncPane) {
	cloud := a.cloudAPI()
	go func() {
		err := cloud.Disconnect()
		a.Update(func() {
			if err != nil {
				a.Toast(err.Error())
				return
			}
			sp.settings, sp.editing, sp.view, sp.form = CloudSettings{}, true, "", nil
			if a.Sync != nil {
				a.Sync.Restart()
			}
		})
	}()
}

// placeName names a location of the bucket: its prefix, or 根目录.
func placeName(prefix string) string {
	if p := strings.TrimSuffix(prefix, "/"); p != "" {
		return p
	}
	return "根目录"
}

func (a *App) syncSetup(s stx, sp *syncPane) {
	c, p := s.c, s.p
	saved := sp.settings
	if sp.form == nil {
		f := &syncForm{secretID: saved.SecretID, bucket: saved.Bucket, region: saved.Region, prefix: saved.Prefix}
		if f.region == "" {
			f.region = "ap-shanghai"
		}
		if saved.Provider == "" && saved.Prefix == "" {
			// Dev and test profiles default to a location of their own (env.go
			// refuses the release app's).
			f.prefix = "daily-notebook"
			if k := a.cloudAPI().EnvKind(); k != "" && k != "release" {
				f.prefix = "daily-notebook-dev"
			}
		}
		sp.form = f
	}
	f := sp.form
	// After a move the SecretKey is still in this device's Keychain.
	hasSavedKey := saved.Provider == "cos" || saved.Moved
	s.body(func() {
		first := true
		if saved.Moved {
			s.notice(true, true, "triangle-exclamation-point", "加密密码已在另一台设备上修改，数据迁到了「"+strings.TrimSuffix(saved.Prefix, "/")+"」。输入新密码重新连接，本机的改动会合并上传", "", nil)
			first = false
		}
		if saved.NeedsKey && !saved.Moved {
			more := ""
			if saved.Encrypted {
				more = " 和加密密码"
			}
			s.notice(true, first, "triangle-exclamation-point", "这个版本的钥匙串里还没有密钥。重新输入 SecretKey"+more+" 即可，不会重新上传或删除数据", "", nil)
		}
		ui.Column(c).Gap(12).AlignItems(ui.Stretch).Children(func() {
			ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
					s.label("存储桶（含 APPID）", "")
					s.field(&f.bucket, fieldOpt{placeholder: "notes-1250000000", label: "存储桶（含 APPID）"})
				})
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
					s.label("地域", "")
					var labels []string
					cur := f.region
					for _, r := range cosRegions {
						labels = append(labels, r[1]+" · "+r[0])
						if r[0] == f.region {
							cur = labels[len(labels)-1]
						}
					}
					if !slices.ContainsFunc(cosRegions, func(r [2]string) bool { return r[0] == f.region }) {
						labels = append(labels, f.region)
					}
					if ui.Select(c.Key("region"), &cur, labels).FillWidth().Height(CtlLg).Label("地域").Changed() {
						f.region = cur
						for _, r := range cosRegions {
							if r[1]+" · "+r[0] == cur {
								f.region = r[0]
							}
						}
					}
				})
			})
			ui.Column(c).AlignItems(ui.Stretch).Children(func() {
				s.label("SecretId", "")
				s.field(&f.secretID, fieldOpt{mono: true, label: "SecretId"})
			})
			ui.Column(c).AlignItems(ui.Stretch).Children(func() {
				s.label("SecretKey", "")
				ph := ""
				if hasSavedKey {
					ph = "已保存，留空则不修改"
				}
				s.field(&f.secretKey, fieldOpt{mono: true, password: true, placeholder: ph, label: "SecretKey"})
			})
			ui.Column(c).AlignItems(ui.Stretch).Children(func() {
				s.label("路径前缀", "")
				s.field(&f.prefix, fieldOpt{mono: true, label: "路径前缀"})
			})
			s.hint("建议用只能读写这个存储桶的子用户密钥，存储桶保持私有。SecretKey 只存在本机钥匙串").Margin(-4, 0, 0, 0)
			ui.Column(c).AlignItems(ui.Stretch).Children(func() {
				s.label("加密密码", "可选")
				ph := "留空则不加密"
				if saved.Encrypted {
					ph = "云端已加密，输入密码"
				}
				if s.field(&f.passphrase, fieldOpt{password: true, placeholder: ph, label: "加密密码"}).Submitted() && !f.busy {
					a.connectCloud(sp)
				}
				s.hintSpans(ui.Span{Text: "数据在本机加密后再上传，其他设备需输入同一密码。"}, s.bold("忘记密码将无法恢复云端数据"))
			})
		})
		if f.err != "" {
			s.formError(f.err, nil, "")
		}
		s.actions(nil, func() {
			if sp.connected() && s.button("取消", "", btnOpt{}) {
				sp.editing, sp.form = false, nil
			}
			label := "连接并同步"
			if f.busy {
				label = "连接中…"
			}
			if s.button(label, "", btnOpt{kind: btnPrimary, disabled: f.busy, spin: f.busy}) {
				a.connectCloud(sp)
			}
		})
		_ = p
	})
}

// connectCloud is connect() of src/sync/service.ts: check and save the
// storage, then the first sync, before the form gives way to the status.
func (a *App) connectCloud(sp *syncPane) {
	f := sp.form
	cloud := a.cloudAPI()
	f.busy, f.err = true, ""
	in := CloudSetup{Provider: "cos", SecretID: f.secretID, SecretKey: f.secretKey, Bucket: f.bucket, Region: f.region, Prefix: f.prefix, Passphrase: f.passphrase}
	go func() {
		s, err := cloud.Connect(context.Background(), in)
		if err == nil {
			a.waitSync(true)
		}
		a.Update(func() {
			f.busy = false
			if err != nil {
				f.err = err.Error()
				return
			}
			sp.settings, sp.editing, sp.form = s, false, nil
		})
	}()
}
