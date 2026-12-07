package gui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// Fakes of the services package main provides.

type fakeSync struct {
	mu       sync.Mutex
	st       SyncState
	restarts int
	runs     int
}

func (f *fakeSync) State() SyncState { f.mu.Lock(); defer f.mu.Unlock(); return f.st }
func (f *fakeSync) SyncNow() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs++
	f.st.Status, f.st.LastSyncAt = "idle", time.Now().UnixMilli()
	f.st.Last = &SyncResult{Pushed: 3, Pulled: 2}
}
func (f *fakeSync) Restart() { f.mu.Lock(); f.restarts++; f.mu.Unlock() }

type fakeCloud struct {
	mu      sync.Mutex
	s       CloudSettings
	setup   CloudSetup
	purged  bool
	verify  CloudVerifyReport
	connErr error
}

func (f *fakeCloud) Settings() (CloudSettings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.s, nil
}
func (f *fakeCloud) Connect(_ context.Context, in CloudSetup) (CloudSettings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.connErr != nil {
		return CloudSettings{}, f.connErr
	}
	f.setup = in
	f.s = CloudSettings{Provider: in.Provider, Bucket: in.Bucket, Region: in.Region, Prefix: in.Prefix, SecretID: in.SecretID, Encrypted: in.Passphrase != ""}
	return f.s, nil
}
func (f *fakeCloud) Disconnect() error { f.mu.Lock(); f.s = CloudSettings{}; f.mu.Unlock(); return nil }
func (f *fakeCloud) EnableEncryption(_ context.Context, pass string) (CloudSettings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.s.Encrypted, f.s.PlainLeft, f.s.PlainPrefix, f.s.Prefix = true, true, f.s.Prefix, f.s.Prefix+"-enc"
	return f.s, nil
}
func (f *fakeCloud) Verify(context.Context) (CloudVerifyReport, error) { return f.verify, nil }
func (f *fakeCloud) PurgePlaintext(context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.purged, f.s.PlainLeft = true, false
	return 42, nil
}
func (f *fakeCloud) ChangePassphrase(context.Context, string, string) (CloudSettings, error) {
	return f.s, errors.New("当前密码不对")
}
func (f *fakeCloud) PurgeOldLocation(context.Context) (int, error) { return 0, nil }
func (f *fakeCloud) SecurityCheck(context.Context) ([]CloudCheckItem, error) {
	return []CloudCheckItem{
		{ID: "bucket", Label: "存储桶不能匿名访问", Status: "ok", Detail: "匿名读取和列出都被拒绝"},
		{ID: "encryption", Label: "端到端加密", Status: "warn", Detail: "数据以明文存在云端"},
		{ID: "filevault", Label: "FileVault", Status: "info", Detail: "无法读取 FileVault 状态"},
	}, nil
}
func (f *fakeCloud) EnvKind() string { return "dev" }

type fakeUpdates struct {
	mu        sync.Mutex
	st        UpdateInfo
	installed bool
}

func (f *fakeUpdates) State() UpdateInfo          { f.mu.Lock(); defer f.mu.Unlock(); return f.st }
func (f *fakeUpdates) Check() (UpdateInfo, error) { return f.State(), nil }
func (f *fakeUpdates) Install() error {
	f.mu.Lock()
	f.installed = true
	f.st.Status = "downloading"
	f.mu.Unlock()
	return nil
}
func (f *fakeUpdates) Restart() {}
func (f *fakeUpdates) SetAutoCheck(on bool) error {
	f.mu.Lock()
	f.st.AutoCheck = on
	f.mu.Unlock()
	return nil
}

type fakeMCP struct {
	mu sync.Mutex
	st MCPStatus
}

func (f *fakeMCP) Status() MCPStatus { f.mu.Lock(); defer f.mu.Unlock(); return f.st }
func (f *fakeMCP) SetEnabled(on bool) error {
	f.mu.Lock()
	f.st.Enabled, f.st.Listening = on, on
	f.mu.Unlock()
	return nil
}

type fakeQuick struct{ s QuickShortcut }

func (f *fakeQuick) Shortcut() QuickShortcut { return f.s }
func (f *fakeQuick) SetShortcut(keys string) error {
	if keys == "Ctrl+Alt+Cmd+J" {
		return errors.New("Ctrl+Alt+Cmd+J 无法使用，可能已被其他应用占用")
	}
	f.s = QuickShortcut{Keys: keys, Active: true}
	return nil
}

type fakeShares struct {
	mu        sync.Mutex
	st        *store.Store
	s         ShareSettings
	published []string
}

func (f *fakeShares) Settings() ShareSettings { return f.s }
func (f *fakeShares) Connect(url, token string) (ShareSettings, error) {
	f.s = ShareSettings{URL: url, Connected: true}
	return f.s, nil
}
func (f *fakeShares) Disconnect() error { f.s = ShareSettings{}; return nil }
func (f *fakeShares) Publish(id string) (string, []string, error) {
	f.mu.Lock()
	f.published = append(f.published, id)
	f.mu.Unlock()
	slug, pub, at := "abc123", int64(1), time.Now().UnixMilli()
	if err := f.st.SaveShare(id, store.SharePatch{Slug: &slug, Public: &pub, PublishedAt: store.Opt[int64]{Set: true, Value: &at}}); err != nil {
		return "", nil, err
	}
	return f.s.URL + "/s/" + slug, nil, nil
}
func (f *fakeShares) Unpublish(id string) error {
	pub := int64(0)
	return f.st.SaveShare(id, store.SharePatch{Public: &pub})
}
func (f *fakeShares) Rotate(string) (string, error)    { return "", nil }
func (f *fakeShares) SetAutoUpdate(string, bool) error { return nil }
func (f *fakeShares) Busy(string) bool                 { return false }

type fakes struct {
	sync    *fakeSync
	cloud   *fakeCloud
	updates *fakeUpdates
	mcp     *fakeMCP
	quick   *fakeQuick
	shares  *fakeShares
}

// newSettingsApp is a test app with every service faked; connected says
// whether sync and the share server are set up.
func newSettingsApp(t *testing.T, layout Layout, theme string, connected bool) (*App, *fakes) {
	a := newTestApp(t, layout, theme)
	f := &fakes{
		sync:  &fakeSync{st: SyncState{Status: "off"}},
		cloud: &fakeCloud{verify: CloudVerifyReport{Records: 0, Files: 0, Sampled: 12}},
		updates: &fakeUpdates{st: UpdateInfo{Current: "0.9.3", Enabled: true, Status: "available", Version: "0.10.0",
			Date: "2026-12-01", Notes: "## 新功能\n- 原生界面，**更快**\n- 设置里的 `AI 接入`\n## 修复\n- 同步偶尔重复上传", AutoCheck: true}},
		mcp: &fakeMCP{st: MCPStatus{Enabled: true, Listening: true, Clients: 1, Command: "/Applications/Daily Notebook.app/Contents/MacOS/daily-notebook",
			Args: []string{"mcp"}, Name: "daily-notebook"}},
		quick:  &fakeQuick{s: QuickShortcut{Keys: "Alt+Space", Active: true}},
		shares: &fakeShares{st: a.Store},
	}
	if connected {
		f.sync.st = SyncState{Status: "idle", LastSyncAt: time.Now().Add(-5 * time.Minute).UnixMilli(), Last: &SyncResult{Pushed: 4, Pulled: 7, Conflicts: 1}}
		f.cloud.s = CloudSettings{Provider: "cos", Bucket: "notes-1250000000", Region: "ap-shanghai", Prefix: "daily-notebook", SecretID: "AKID"}
		f.shares.s = ShareSettings{URL: "https://share.example.com", Connected: true}
	}
	a.Sync = f.sync
	a.Svc.ShowQuickPanel = func() {}
	a.Svc.Get = func(name string) any {
		switch name {
		case "cloud":
			return f.cloud
		case "updates":
			return f.updates
		case "mcp":
			return f.mcp
		case "quick":
			return f.quick
		case "shares":
			return f.shares
		}
		return nil
	}
	return a, f
}

// waitFor runs frames until cond holds: the services answer from goroutines.
func waitFor(t *testing.T, tt *ui.Tester, what string, cond func() bool) {
	t.Helper()
	for i := 0; i < 300; i++ {
		tt.Frame()
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("waiting for %s; texts %q", what, tt.Texts())
}

// clickRole clicks the element of a role named name: a field or a switch
// whose label also shows as text beside it.
func clickRole(t *testing.T, tt *ui.Tester, role ui.Role, name string) {
	t.Helper()
	info, ok := tt.AccessByRole(role, name)
	if !ok {
		t.Fatalf("no %v %q; texts %q", role, name, tt.Texts())
	}
	r := info.Bounds
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
}

func typeIn(t *testing.T, tt *ui.Tester, name, text string) {
	t.Helper()
	clickRole(t, tt, ui.RoleTextField, name)
	tt.Type(text)
}

func click(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.Click(name); err != nil {
		t.Fatalf("click %q: %v; texts %q", name, err, tt.Texts())
	}
}

func TestSettingsSnapshots(t *testing.T) {
	for _, l := range Layouts {
		for _, theme := range []string{"light", "dark"} {
			a, _ := newSettingsApp(t, l, theme, true)
			tt := newTester(a)
			a.Settings = "general"
			tt.Frame()
			settle(tt) // the dialog fades in
			snapshot(t, tt, "settings-general-"+string(l)+"-"+theme)
			a.Settings = "sync"
			waitFor(t, tt, "the sync status", func() bool { return tt.HasText("上次同步") })
			settle(tt) // the dialog fades in
			snapshot(t, tt, "settings-sync-"+string(l)+"-"+theme)
			a.Settings = ""
			n, err := a.Store.CreateNote(store.NewNote{})
			if err != nil {
				t.Fatal(err)
			}
			a.ShareNoteID = n
			waitFor(t, tt, "the share dialog", func() bool { return tt.HasText("谁可以查看") })
			settle(tt) // the dialog fades in
			snapshot(t, tt, "share-private-"+string(l)+"-"+theme)
			click(t, tt, "公开")
			waitFor(t, tt, "the link", func() bool { return tt.HasText("更新网页") })
			settle(tt) // the dialog fades in
			snapshot(t, tt, "share-public-"+string(l)+"-"+theme)
			a.ShareNoteID = ""
			if l != LayoutConsole {
				continue
			}
			for _, pg := range [][2]string{{"ai", "1 个客户端已连接"}, {"share", "已保存在钥匙串"}, {"update", "新版本 0.10.0"}, {"shortcuts", "新建笔记"}} {
				a.Settings = SettingsPage(pg[0])
				waitFor(t, tt, pg[0], func() bool { return tt.HasText(pg[1]) })
				settle(tt) // the dialog fades in
				snapshot(t, tt, "settings-"+pg[0]+"-"+theme)
			}
			a.Settings = "sync"
			tt.Frame()
			click(t, tt, "修改设置")
			tt.Frame()
			settle(tt) // the dialog fades in
			snapshot(t, tt, "settings-sync-form-"+theme)
			a.Settings = ""
			tt.Frame()
		}
	}
}

func TestSettingsGeneral(t *testing.T) {
	a, _ := newSettingsApp(t, LayoutConsole, "light", false)
	tt := newTester(a)
	a.Settings = "general"
	tt.Frame()
	click(t, tt, "深色")
	if a.Prefs.Theme != "dark" {
		t.Errorf("theme %q", a.Prefs.Theme)
	}
	click(t, tt, "邮件")
	if a.Prefs.Layout != LayoutMail {
		t.Errorf("layout %q", a.Prefs.Layout)
	}
	click(t, tt, "紫")
	if a.Prefs.Accent != "purple" {
		t.Errorf("accent %q", a.Prefs.Accent)
	}
	if got := QuickKeysLabel(a); got != "⌥Space" {
		t.Errorf("quick keys %q", got)
	}
	if a.AutoLocalizeOn() != true {
		t.Error("auto localize off by default")
	}
	clickRole(t, tt, ui.RoleSwitch, "粘贴时下载外链资源")
	if a.AutoLocalizeOn() {
		t.Error("auto localize still on")
	}
	click(t, tt, "快捷键")
	if a.Settings != "shortcuts" || !tt.HasText("新建笔记") || !tt.HasText("⌘N") {
		t.Errorf("shortcuts page: %q %q", a.Settings, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if a.Settings != "" {
		t.Errorf("escape left settings on %q", a.Settings)
	}
}

func TestQuickKeysText(t *testing.T) {
	for in, want := range map[string]string{"Alt+Space": "⌥Space", "Ctrl+Alt+Cmd+J": "⌃⌥⌘J", "Shift+Alt+Space": "⌥⇧Space", "": "关闭"} {
		if got := quickKeysText(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestSyncConnect(t *testing.T) {
	a, f := newSettingsApp(t, LayoutConsole, "light", false)
	tt := newTester(a)
	a.Settings = "sync"
	waitFor(t, tt, "the form", func() bool { return tt.HasText("连接并同步") })
	typeIn(t, tt, "存储桶（含 APPID）", "notes-1")
	typeIn(t, tt, "SecretId", "AKID")
	typeIn(t, tt, "SecretKey", "secret")
	click(t, tt, "连接并同步")
	waitFor(t, tt, "the status", func() bool { return tt.HasText("上次同步") })
	if f.cloud.setup.Bucket != "notes-1" || f.cloud.setup.SecretKey != "secret" || f.cloud.setup.Region != "ap-shanghai" || f.cloud.setup.Prefix != "daily-notebook-dev" {
		t.Errorf("setup %+v", f.cloud.setup)
	}
	if f.sync.restarts != 1 || f.sync.runs != 1 {
		t.Errorf("restarts %d runs %d", f.sync.restarts, f.sync.runs)
	}
	// 断开 asks first; Enter answers with the default button.
	click(t, tt, "断开")
	tt.Key(0, ui.KeyEnter)
	waitFor(t, tt, "the form again", func() bool { return tt.HasText("连接并同步") })
	if f.cloud.s.Provider != "" || f.sync.restarts != 2 {
		t.Errorf("after disconnect: %+v, restarts %d", f.cloud.s, f.sync.restarts)
	}
}

func TestEncryptWizard(t *testing.T) {
	a, f := newSettingsApp(t, LayoutConsole, "dark", true)
	tt := newTester(a)
	a.Settings = "sync"
	waitFor(t, tt, "the status", func() bool { return tt.HasText("开启端到端加密…") })
	click(t, tt, "开启端到端加密…")
	tt.Frame()
	snapshot(t, tt, "settings-encrypt-form")
	typeIn(t, tt, "加密密码（至少 8 位）", "12345678")
	typeIn(t, tt, "再输入一次", "1234567")
	if !tt.HasText("两次输入不一致") {
		t.Error("no mismatch note")
	}
	tt.Type("8")
	click(t, tt, "我知道：忘记这个密码，云端数据将无法恢复（本机数据不受影响）")
	click(t, tt, "开始加密")
	waitFor(t, tt, "verified", func() bool { return tt.HasText("删除明文副本") })
	snapshot(t, tt, "settings-encrypt-verified")
	click(t, tt, "删除明文副本")
	tt.Frame()
	snapshot(t, tt, "settings-encrypt-confirm")
	tt.Key(0, ui.KeyEnter)
	waitFor(t, tt, "done", func() bool { return tt.HasText("已删除 42 个明文对象，云端现在只有密文") })
	if !f.cloud.purged {
		t.Error("not purged")
	}
	snapshot(t, tt, "settings-encrypt-done")
	click(t, tt, "返回")
	click(t, tt, "安全检查")
	waitFor(t, tt, "the check", func() bool { return tt.HasText("1 项建议处理") })
	snapshot(t, tt, "settings-security-check")
}

func TestRekeyError(t *testing.T) {
	a, _ := newSettingsApp(t, LayoutConsole, "light", true)
	a.Sync.(*fakeSync).st.Status = "idle"
	tt := newTester(a)
	a.Svc.Get("cloud").(*fakeCloud).s.Encrypted = true
	a.Settings = "sync"
	waitFor(t, tt, "the status", func() bool { return tt.HasText("修改加密密码…") })
	click(t, tt, "修改加密密码…")
	typeIn(t, tt, "当前加密密码", "oldpassword")
	typeIn(t, tt, "新密码（至少 8 位）", "newpassword")
	typeIn(t, tt, "再输入一次新密码", "newpassword")
	click(t, tt, "我知道：其他设备要输入新密码才能继续同步；忘记新密码，云端数据将无法恢复（本机数据不受影响）")
	click(t, tt, "修改密码")
	waitFor(t, tt, "the error", func() bool { return tt.HasText("当前密码不对") })
	snapshot(t, tt, "settings-rekey-error")
}

func TestUpdatePane(t *testing.T) {
	a, f := newSettingsApp(t, LayoutConsole, "light", true)
	tt := newTester(a)
	a.Settings = "general"
	tt.Frame()
	if _, ok := tt.Find("有新版本"); !ok {
		t.Error("no update dot")
	}
	a.Settings = "update"
	tt.Frame()
	if !tt.HasText("新版本 0.10.0") || !tt.HasText("原生界面，更快") {
		t.Errorf("texts %q", tt.Texts())
	}
	click(t, tt, "下载并安装")
	waitFor(t, tt, "the download", func() bool { return tt.HasText("正在下载…") })
	if !f.updates.installed {
		t.Error("not installed")
	}
}

func TestMCPPane(t *testing.T) {
	a, f := newSettingsApp(t, LayoutConsole, "light", true)
	tt := newTester(a)
	a.Settings = "ai"
	waitFor(t, tt, "the status", func() bool { return tt.HasText("1 个客户端已连接") })
	want := "claude mcp add --scope user daily-notebook -- '/Applications/Daily Notebook.app/Contents/MacOS/daily-notebook' mcp"
	if !tt.HasText(want) {
		t.Errorf("no command %q in %q", want, tt.Texts())
	}
	click(t, tt, "复制")
	if got := tt.Clipboard(); got != want {
		t.Errorf("clipboard %q", got)
	}
	click(t, tt, "Codex")
	if !tt.HasText("环境变量") && !tt.HasText("参数") {
		t.Errorf("no form fields: %q", tt.Texts())
	}
	click(t, tt, "Claude Desktop、Cursor")
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), `"mcpServers"`) {
		t.Error("no json config")
	}
	clickRole(t, tt, ui.RoleSwitch, "允许 AI 通过 MCP 访问")
	waitFor(t, tt, "turned off", func() bool { return !f.mcp.Status().Enabled && !tt.HasText("1 个客户端已连接") })
}

func TestSharePane(t *testing.T) {
	a, f := newSettingsApp(t, LayoutConsole, "light", false)
	tt := newTester(a)
	a.Settings = "share"
	waitFor(t, tt, "the form", func() bool { return tt.HasText("上传令牌") })
	typeIn(t, tt, "服务器地址", "https://share.example.com")
	typeIn(t, tt, "上传令牌", "tok")
	click(t, tt, "连接")
	waitFor(t, tt, "connected", func() bool { return tt.HasText("已保存在钥匙串") })
	if !tt.HasText("还没有分享过笔记") {
		t.Errorf("texts %q", tt.Texts())
	}
	id, _ := a.Store.CreateNote(store.NewNote{})
	if _, _, err := f.shares.Publish(id); err != nil {
		t.Fatal(err)
	}
	a.Changed()
	tt.Frame()
	if !tt.HasText("无标题") || !tt.HasText("设为私有") {
		t.Errorf("texts %q", tt.Texts())
	}
	click(t, tt, "复制链接")
	if got := tt.Clipboard(); got != "https://share.example.com/s/abc123" {
		t.Errorf("clipboard %q", got)
	}
	click(t, tt, "设为私有")
	waitFor(t, tt, "private", func() bool {
		sh, _ := a.Store.GetShare(id)
		return sh != nil && sh.Public == 0
	})
	tt.Frame()
	click(t, tt, "无标题")
	if a.Settings != "" || a.NoteID != id {
		t.Errorf("opening the note: settings %q note %q", a.Settings, a.NoteID)
	}
}

func TestShareDialog(t *testing.T) {
	a, f := newSettingsApp(t, LayoutConsole, "light", true)
	tt := newTester(a)
	id, _ := a.Store.CreateNote(store.NewNote{})
	a.ShareNoteID = id
	waitFor(t, tt, "the dialog", func() bool { return tt.HasText("谁可以查看") })
	click(t, tt, "公开")
	waitFor(t, tt, "public", func() bool { return tt.HasText("更新网页") })
	if len(f.shares.published) != 1 || tt.Clipboard() != "https://share.example.com/s/abc123" {
		t.Errorf("published %v, clipboard %q", f.shares.published, tt.Clipboard())
	}
	click(t, tt, "完成")
	if a.ShareNoteID != "" {
		t.Error("still open")
	}
	// Not connected: the way to the settings.
	f.shares.s = ShareSettings{}
	a.setShareSettings(ShareSettings{})
	a.ShareNoteID = id
	tt.Frame()
	snapshot(t, tt, "share-not-connected")
	click(t, tt, "连接分享服务器…")
	if a.ShareNoteID != "" || a.Settings != "share" {
		t.Errorf("share %q settings %q", a.ShareNoteID, a.Settings)
	}
}

func TestSettingsUnavailable(t *testing.T) {
	a := newTestApp(t, LayoutConsole, "light")
	tt := newTester(a)
	for pg, want := range map[SettingsPage]string{"sync": "同步仅在桌面应用中可用", "ai": "AI 接入仅在桌面应用中可用",
		"share": "分享仅在桌面应用中可用", "update": "软件更新仅在桌面应用中可用", "general": "仅桌面应用可用"} {
		a.Settings = pg
		tt.Frame()
		if !tt.HasText(want) {
			t.Errorf("%s: no %q in %q", pg, want, tt.Texts())
		}
	}
}
