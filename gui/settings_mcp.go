package gui

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// Settings → AI 接入 (McpPane.tsx): lets AI models and agents use the
// notebook over MCP (mcp.go), with what to paste into each client.

type mcpPane struct {
	status   *MCPStatus
	fetching bool
	fetched  time.Time
	busy     bool
	err      string
	client   string
	copied   map[string]time.Time
}

// mcpClient is what one AI client needs to connect.
type mcpClient struct {
	id, label string
	how       string // where the text goes
	text      string
	formHow   string
	fields    [][2]string // a client set up in a form: each field's value
	hint      string
}

var shellSafe = regexp.MustCompile(`^[\w@%+=:,./-]+$`)

// shWord is a shell word, quoted when it needs to be (paths have spaces).
func shWord(s string) string {
	if shellSafe.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func jsonStr(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// mcpClients is clients() of McpPane.tsx: the commands and the config for
// the binary and profile this app runs as.
func mcpClients(s MCPStatus) []mcpClient {
	var keys []string
	for k := range s.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	run := []string{shWord(s.Command)}
	for _, a := range s.Args {
		run = append(run, shWord(a))
	}
	cc := []string{"claude mcp add --scope user"}
	cx := []string{"codex mcp add"}
	for _, k := range keys {
		cc = append(cc, "-e "+k+"="+shWord(s.Env[k]))
		cx = append(cx, "--env "+k+"="+shWord(s.Env[k]))
	}
	cc = append(append(cc, s.Name, "--"), run...)
	cx = append(append(cx, s.Name, "--"), run...)
	var args []string
	for _, a := range s.Args {
		args = append(args, jsonStr(a))
	}
	fields := []string{
		`"command": ` + jsonStr(s.Command),
		`"args": [` + strings.Join(args, ", ") + `]`,
	}
	if len(keys) > 0 {
		var env []string
		for _, k := range keys {
			env = append(env, jsonStr(k)+": "+jsonStr(s.Env[k]))
		}
		fields = append(fields, `"env": { `+strings.Join(env, ", ")+` }`)
	}
	for i, f := range fields {
		fields[i] = "      " + f
	}
	conf := strings.Join([]string{
		"{",
		`  "mcpServers": {`,
		"    " + jsonStr(s.Name) + ": {",
		strings.Join(fields, ",\n"),
		"    }",
		"  }",
		"}",
	}, "\n")
	form := [][2]string{{"名称", s.Name}, {"命令", s.Command}, {"参数", strings.Join(s.Args, " ")}}
	for _, k := range keys {
		form = append(form, [2]string{"环境变量", k + "=" + s.Env[k]})
	}
	return []mcpClient{
		{id: "claude-code", label: "Claude Code", how: "在终端运行", text: strings.Join(cc, " "),
			hint: "对所有项目生效，在 Claude Code 里输入 /mcp 查看连接状态"},
		{id: "codex", label: "Codex", how: "命令行：在终端运行", text: strings.Join(cx, " "),
			formHow: "桌面应用：设置 → MCP servers → Add server，选 STDIO，逐项填入", fields: form,
			hint: "命令行、IDE 插件和桌面应用共用 ~/.codex/config.toml，加一次即可。桌面应用里保存后点 Restart"},
		{id: "json", label: "Claude Desktop、Cursor", how: "加到 MCP 配置文件里", text: conf,
			hint: "Claude Desktop：设置 → 开发者 → 编辑配置；Cursor：~/.cursor/mcp.json。改完重启客户端"},
	}
}

func (a *App) fetchMCP(m *mcpPane) {
	api := a.mcpAPI()
	if m.fetching {
		return
	}
	m.fetching = true
	go func() {
		s := api.Status()
		a.Update(func() { m.status, m.fetching, m.fetched = &s, false, time.Now() })
	}()
}

func (a *App) mcpPane(s stx, st *settingsUI) {
	c, p := s.c, s.p
	api := a.mcpAPI()
	if api == nil {
		s.unavailable("AI 接入仅在桌面应用中可用")
		return
	}
	if st.mcp == nil {
		st.mcp = &mcpPane{client: "claude-code", copied: map[string]time.Time{}}
		a.fetchMCP(st.mcp)
	}
	m := st.mcp
	// The connection count.
	if time.Since(m.fetched) >= 3*time.Second {
		a.fetchMCP(m)
	}
	c.After(3 * time.Second)
	if m.status == nil {
		s.body(func() {})
		return
	}
	ms := *m.status
	s.body(func() {
		// The switch says on or off; the note only adds what it can't.
		state := ""
		if ms.Enabled {
			switch {
			case ms.Listening && ms.Clients > 0:
				state = fmt.Sprintf("%d 个客户端已连接", ms.Clients)
			case ms.Listening:
				state = "等待客户端连接"
			default:
				state = "没有启动"
				if ms.Error != "" {
					state += "：" + ms.Error
				}
			}
		}
		var hint func()
		if state != "" {
			hint = func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					if ms.Listening {
						ui.Box(c).Size(6, 6).Radius(3).Background(p.Green)
					}
					s.rowHint(state).Grow(1).MinWidth(0)
				})
			}
		}
		s.row("允许 AI 通过 MCP 访问", true, hint, func() {
			on := ms.Enabled
			if s.toggle(&on, "允许 AI 通过 MCP 访问", m.busy) {
				m.busy, m.err = true, ""
				go func() {
					err := api.SetEnabled(on)
					s := api.Status()
					a.Update(func() { m.busy, m.err, m.status = false, errText(err), &s })
				}()
			}
		})
		if m.err != "" {
			s.formError(m.err, nil, "")
		}
		s.hint("接入的 AI 可以查询和修改笔记、日记、待办、账目和事项，删除的笔记进回收站。只在本机连接，数据不经过服务器").Margin(8, 0, 0, 0)

		all := mcpClients(ms)
		client := all[0]
		var opts []segOpt
		for _, cl := range all {
			opts = append(opts, segOpt{value: cl.id, label: cl.label})
			if cl.id == m.client {
				client = cl
			}
		}
		ui.Row(c).Gap(12).Margin(24, 0, 0, 0).AlignItems(ui.Center).Children(func() {
			Txt(c, "连接方式", FsSm, p.Text3).FontWeight(500)
			ui.Spacer(c)
			if v := s.seg("mcp-client", client.id, opts, false); v != "" {
				m.client = v
			}
		})
		a.mcpSnippet(s, m, client.id, client.how, client.text)
		if client.fields != nil {
			a.mcpFields(s, m, client.id, client.formHow, client.fields)
		}
		s.hint(client.hint).Margin(8, 0, 0, 0)
	})
}

// copyBtn is CopyButton: 复制, then 已复制 for a moment.
func (a *App) copyBtn(s stx, m *mcpPane, key, text string, label bool) {
	at, ok := m.copied[key]
	copied := ok && s.c.Now().Sub(at) < 1500*time.Millisecond
	if copied {
		s.c.After(1500*time.Millisecond - s.c.Now().Sub(at))
	}
	icon, l, tip := "copy", "复制", ""
	if copied {
		icon, l = "check", "已复制"
	}
	if !label {
		tip, l = l, ""
	}
	if s.button(l, icon, btnOpt{kind: btnGhost, small: true, tip: tip}) {
		s.c.WriteClipboard(text)
		m.copied[key] = s.c.Now()
	}
}

// mcpSnippet is .mcp-snippet: a label, a copy button, and the text.
func (a *App) mcpSnippet(s stx, m *mcpPane, id, label, text string) {
	c, p := s.c, s.p
	ui.Column(c.Key("snippet-"+id)).Margin(12, 0, 0, 0).Radius(Radius).Border(1, p.Border).Background(p.Surface2).AlignItems(ui.Stretch).Children(func() {
		ui.Row(c).Gap(8).Padding(4, 4, 0, 12).AlignItems(ui.Center).Children(func() {
			Txt(c, label, FsSm, p.Text3).Grow(1).MinWidth(0)
			a.copyBtn(s, m, id, text, true)
		})
		Mono(Txt(c, text, FsSm, p.Text)).LineHeight(1.6).Padding(4, 12, 12, 12).Selectable()
	})
}

// mcpFields is a form's fields, each value with its own copy button.
func (a *App) mcpFields(s stx, m *mcpPane, id, label string, fields [][2]string) {
	c, p := s.c, s.p
	ui.Column(c.Key("fields-"+id)).Margin(12, 0, 0, 0).Radius(Radius).Border(1, p.Border).Background(p.Surface2).AlignItems(ui.Stretch).Children(func() {
		ui.Row(c).Padding(4, 4, 0, 12).MinHeight(CtlSm + 4).AlignItems(ui.Center).Children(func() {
			Txt(c, label, FsSm, p.Text3).Grow(1).MinWidth(0)
		})
		ui.Column(c).Padding(4, 4, 8, 12).AlignItems(ui.Stretch).Children(func() {
			for i, f := range fields {
				ui.Row(c.Key(i)).Gap(12).MinHeight(Ctl).AlignItems(ui.Center).Children(func() {
					Txt(c, f[0], FsSm, p.Text3).Width(56).Shrink(0)
					Mono(Txt(c, f[1], FsSm, p.Text)).LineHeight(1.6).Grow(1).MinWidth(0).Selectable()
					a.copyBtn(s, m, fmt.Sprintf("%s-%d", id, i), f[1], false)
				})
			}
		})
	})
}
