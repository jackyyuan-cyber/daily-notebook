package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"daily-notebook/internal/store"
)

// The app answers on its socket from the store itself: a tool call writes
// there, and an answer comes back on the same connection.
func TestMCPServesStore(t *testing.T) {
	defer func(env Environment) { currentEnv = env }(currentEnv)
	dir, err := os.MkdirTemp("", "dn")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	currentEnv = Environment{Kind: "release", DataDir: dir}
	st, err := store.OpenIn(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	defer func() {
		stopMCP()
		mcpState.mu.Lock()
		mcpState.srv = nil
		mcpState.mu.Unlock()
	}()

	// Before the store is there, a request gets an error, not silence.
	if out := answerMCP([]byte(`{"jsonrpc":"2.0","id":1,"method":"ping"}`)); !strings.Contains(string(out), `"error"`) {
		t.Errorf("without a store: %s", out)
	}
	if err := startMCPOn(st); err != nil {
		t.Fatal(err)
	}
	if !(MCP{}).Status().Listening {
		t.Fatal("not listening")
	}
	c, err := net.Dial("unix", mcpSocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	in := bufio.NewReader(c)
	ask := func(line string) string {
		t.Helper()
		c.SetDeadline(time.Now().Add(5 * time.Second))
		if _, err := c.Write([]byte(line + "\n")); err != nil {
			t.Fatal(err)
		}
		out, err := in.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := ask(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`); !strings.Contains(out, `"protocolVersion":"2025-06-18"`) {
		t.Errorf("initialize: %s", out)
	}
	// A notification gets no answer: the next line read is the ping's.
	c.Write([]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n"))
	if out := ask(`{"jsonrpc":"2.0","id":"p","method":"ping"}`); out != `{"jsonrpc":"2.0","id":"p","result":{}}`+"\n" {
		t.Errorf("ping: %q", out)
	}
	out := ask(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"save_todo","arguments":{"title":"买牛奶"}}}`)
	if !strings.Contains(out, `\"title\": \"买牛奶\"`) || strings.Contains(out, "isError") {
		t.Errorf("save_todo: %s", out)
	}
	todos, err := st.ListTodos(store.TodosAll)
	if err != nil || len(todos) != 1 || todos[0].Title != "买牛奶" {
		t.Errorf("store has %+v, %v", todos, err)
	}
}

func TestMCPSocketPath(t *testing.T) {
	short := mcpSocketPath("/Users/a/Library/Application Support/Daily Notebook")
	if short != "/Users/a/Library/Application Support/Daily Notebook/mcp.sock" {
		t.Errorf("short = %q", short)
	}
	long := "/Users/a/Library/Application Support/" + strings.Repeat("x", 80)
	p := mcpSocketPath(long)
	if len(p) >= 104 || !strings.HasPrefix(filepath.Base(p), "dn-mcp-") {
		t.Errorf("long = %q", p)
	}
	if p != mcpSocketPath(long) || p == mcpSocketPath(long+"y") {
		t.Error("the fallback is not one path per data folder")
	}
}

func TestRequestID(t *testing.T) {
	for _, tc := range []struct {
		line string
		id   string
		ok   bool
	}{
		{`{"jsonrpc":"2.0","id":7,"method":"tools/list"}`, "7", true},
		{`{"jsonrpc":"2.0","id":"a","method":"ping"}`, `"a"`, true},
		{`{"jsonrpc":"2.0","method":"notifications/initialized"}`, "", false},
		{`{"jsonrpc":"2.0","id":7,"result":{}}`, "", false}, // a response
		{`not json`, "", false},
	} {
		id, ok := requestID([]byte(tc.line))
		if ok != tc.ok || string(id) != tc.id {
			t.Errorf("%s: %s %v", tc.line, id, ok)
		}
	}
	if rpcError(nil, false, "x") != nil {
		t.Error("a notification got an answer")
	}
	var m struct {
		ID    int `json:"id"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rpcError(json.RawMessage("3"), true, "坏了"), &m); err != nil || m.ID != 3 || m.Error.Message != "坏了" {
		t.Errorf("rpcError = %+v, %v", m, err)
	}
}

func TestMCPSetting(t *testing.T) {
	defer func(env Environment) { currentEnv = env }(currentEnv)
	currentEnv = Environment{Kind: "release", DataDir: t.TempDir()}
	if !mcpEnabled() {
		t.Error("off by default")
	}
	f, _ := mcpSettingFile()
	os.WriteFile(f, []byte("off"), 0o600)
	if mcpEnabled() {
		t.Error("still on after turning it off")
	}
	r := &relay{sock: mcpSocketPath(currentEnv.DataDir), out: &bytes.Buffer{}, pending: map[string]bool{}}
	if _, err := r.connect(); err == nil || !strings.Contains(err.Error(), "已关闭") {
		t.Errorf("connect while off: %v", err)
	}
}

// fakeApp answers every request on the socket with its own name, until it
// is stopped, or holds back the answers when told to.
type fakeApp struct {
	ln    net.Listener
	name  string
	mu    sync.Mutex
	conns []net.Conn
	hold  atomic.Bool
}

func startFake(t *testing.T, sock, name string, hold bool) *fakeApp {
	t.Helper()
	os.Remove(sock)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeApp{ln: ln, name: name}
	f.hold.Store(hold)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			f.mu.Lock()
			f.conns = append(f.conns, c)
			f.mu.Unlock()
			go func() {
				in := bufio.NewReader(c)
				for {
					line, err := in.ReadBytes('\n')
					if err != nil {
						return
					}
					id, ok := requestID(line)
					if ok && !f.hold.Load() {
						out, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]string{"app": f.name}})
						c.Write(append(out, '\n'))
					}
				}
			}()
		}
	}()
	return f
}

func (f *fakeApp) stop() {
	f.ln.Close()
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.conns {
		c.Close()
	}
}

type lines struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

// wait returns the output once it has n lines.
func (l *lines) wait(t *testing.T, n int) []string {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		l.mu.Lock()
		s := strings.TrimSpace(l.buf.String())
		l.mu.Unlock()
		if got := strings.Split(s, "\n"); s != "" && len(got) >= n {
			return got
		}
	}
	t.Fatalf("waited for %d lines, have %q", n, l.buf.String())
	return nil
}

func TestRelayReconnects(t *testing.T) {
	defer func(env Environment) { currentEnv = env }(currentEnv)
	dir, err := os.MkdirTemp("", "dn")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	currentEnv = Environment{Kind: "release", DataDir: dir}
	sock := mcpSocketPath(dir)
	out := &lines{}
	r := &relay{sock: sock, out: out, pending: map[string]bool{}}

	// The app answers; a notification gets no answer.
	first := startFake(t, sock, "first", false)
	r.send([]byte(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	r.send([]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
	if got := out.wait(t, 1); !strings.Contains(got[0], `"first"`) {
		t.Fatalf("got %q", got)
	}

	// It quits with a request open: the request fails instead of hanging.
	first.hold.Store(true)
	r.send([]byte(`{"jsonrpc":"2.0","id":2,"method":"ping"}`))
	time.Sleep(50 * time.Millisecond)
	first.stop()
	if got := out.wait(t, 2); !strings.Contains(got[1], `"id":2`) || !strings.Contains(got[1], "error") {
		t.Fatalf("got %q", got)
	}

	// It comes back: the next request reaches the new one.
	second := startFake(t, sock, "second", false)
	defer second.stop()
	r.send([]byte(`{"jsonrpc":"2.0","id":3,"method":"ping"}`))
	if got := out.wait(t, 3); !strings.Contains(got[2], `"second"`) || !strings.Contains(got[2], `"id":3`) {
		t.Fatalf("got %q", got)
	}
	r.close()
}

func TestRelayWithoutApp(t *testing.T) {
	defer func(env Environment) { currentEnv = env }(currentEnv)
	currentEnv = Environment{Kind: "dev", DataDir: t.TempDir()}
	out := &lines{}
	r := &relay{sock: mcpSocketPath(currentEnv.DataDir), out: out, pending: map[string]bool{}}
	r.send([]byte(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`))
	if got := out.wait(t, 1); !strings.Contains(got[0], "bun run dev") {
		t.Fatalf("got %q", got)
	}
}
