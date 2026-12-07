package main

// MCP: AI models and agents (Claude, Cursor, any Model Context Protocol
// client) query and change the notebook, journal, todos and ledger.
//
// The server is internal/mcptools, working on the app's store, so an
// agent's change lands exactly as the person's own would: lists refresh
// (the store's change notification), open editors reload, sync uploads it.
// This file carries the messages:
//
//   - The running app listens on a Unix socket in its data folder (mcp.sock,
//     owner only) and answers every JSON-RPC line it reads with mcptools.
//   - The client starts this same binary as `<app> mcp`: a stdio relay that
//     connects to that socket, opening the app first if it isn't running,
//     and reconnects when the app restarts (after an update, say).
//
// The relay reaches the copy of the app it belongs to: the release app's
// binary the real notebook, the dev build the dev data, DN_PROFILE a profile.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"daily-notebook/internal/mcptools"
	"daily-notebook/internal/store"
)

// MCP is the settings' view of the MCP server.
type MCP struct{}

// MCPStatus tells the settings whether agents can connect, and how.
type MCPStatus struct {
	// Enabled is the setting; Listening whether the socket is open.
	Enabled   bool `json:"enabled"`
	Listening bool `json:"listening"`
	// Error is why the socket could not be opened.
	Error string `json:"error,omitempty"`
	// Clients is how many relays are connected now.
	Clients int `json:"clients"`
	// Command and Args start the relay; Env is set for a test profile.
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env,omitempty"`
	// Name is the server name to give the client.
	Name string `json:"name"`
}

var mcpState struct {
	mu      sync.Mutex
	ln      net.Listener
	err     error
	clients map[net.Conn]bool
	// srv answers the requests; made by the first startMCP.
	srv *mcptools.Server
}

// mcpRequestTimeout bounds how long the relay waits for the answers still
// on their way after the client closed.
const mcpRequestTimeout = 2 * time.Minute

// Status reports the MCP server and the command that connects to it.
func (MCP) Status() MCPStatus {
	exe, _ := os.Executable()
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	s := MCPStatus{Enabled: mcpEnabled(), Command: exe, Args: []string{"mcp"}, Name: mcpServerName()}
	if currentEnv.Kind == "profile" {
		s.Env = map[string]string{"DN_PROFILE": currentEnv.Profile}
	}
	mcpState.mu.Lock()
	defer mcpState.mu.Unlock()
	s.Listening = mcpState.ln != nil
	if mcpState.err != nil {
		s.Error = mcpState.err.Error()
	}
	s.Clients = len(mcpState.clients)
	return s
}

// SetEnabled turns the MCP server on or off and remembers it. Turning it
// off disconnects every agent at once.
func (MCP) SetEnabled(on bool) error {
	f, err := mcpSettingFile()
	if err != nil {
		return err
	}
	if err := os.WriteFile(f, []byte(map[bool]string{true: "on", false: "off"}[on]), 0o600); err != nil {
		return err
	}
	if on {
		return startMCP()
	}
	stopMCP()
	return nil
}

func mcpServerName() string {
	switch currentEnv.Kind {
	case "dev":
		return "daily-notebook-dev"
	case "profile":
		return "daily-notebook-" + currentEnv.Profile
	}
	return "daily-notebook"
}

func mcpSettingFile() (string, error) {
	if currentEnv.DataDir == "" {
		return "", errors.New("no data folder")
	}
	return filepath.Join(currentEnv.DataDir, "mcp"), nil
}

// mcpEnabled is the setting: on unless turned off.
func mcpEnabled() bool {
	f, err := mcpSettingFile()
	if err != nil {
		return false
	}
	b, err := os.ReadFile(f)
	return err != nil || strings.TrimSpace(string(b)) != "off"
}

// mcpSocketPath is where the app of a data folder listens. Socket paths are
// limited to about 100 bytes, so a long one moves to the temp folder under a
// name derived from the data folder.
func mcpSocketPath(dataDir string) string {
	p := filepath.Join(dataDir, "mcp.sock")
	if len(p) < 100 {
		return p
	}
	sum := sha256.Sum256([]byte(dataDir))
	return filepath.Join(os.TempDir(), "dn-mcp-"+hex.EncodeToString(sum[:8])+".sock")
}

// startMCP serves the app's store (app.Store) on the socket if the setting
// allows it.
func startMCP() error {
	var st *store.Store
	if app != nil {
		st = app.Store
	}
	return startMCPOn(st)
}

// startMCPOn makes the server on st (the first time; later calls keep it)
// and opens the socket if the setting allows it. A socket another copy of
// this app answers on is left alone; a stale one is replaced.
func startMCPOn(st *store.Store) error {
	mcpState.mu.Lock()
	defer mcpState.mu.Unlock()
	if st != nil && mcpState.srv == nil {
		mcpState.srv = mcptools.New(st, mcpOptions())
	}
	if !mcpEnabled() || mcpState.ln != nil {
		return nil
	}
	sock := mcpSocketPath(currentEnv.DataDir)
	if c, err := net.DialTimeout("unix", sock, time.Second); err == nil {
		c.Close()
		mcpState.err = errors.New("另一个 Daily Notebook 已在提供 MCP 服务")
		return mcpState.err
	}
	_ = os.Remove(sock)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		mcpState.err = err
		return err
	}
	// Only this user may connect: the socket reads and writes everything.
	if err := os.Chmod(sock, 0o600); err != nil {
		ln.Close()
		mcpState.err = err
		return err
	}
	mcpState.ln, mcpState.err = ln, nil
	mcpState.clients = map[net.Conn]bool{}
	go acceptMCP(ln)
	return nil
}

func stopMCP() {
	mcpState.mu.Lock()
	defer mcpState.mu.Unlock()
	if mcpState.ln != nil {
		mcpState.ln.Close() // the listener removes the socket file
		mcpState.ln = nil
	}
	for c := range mcpState.clients {
		c.Close()
	}
	mcpState.clients = nil
	mcpState.err = nil
}

func acceptMCP(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return // closed
		}
		mcpState.mu.Lock()
		if mcpState.ln != ln {
			mcpState.mu.Unlock()
			c.Close()
			return
		}
		mcpState.clients[c] = true
		mcpState.mu.Unlock()
		go serveMCP(c)
	}
}

// serveMCP answers one relay: a line of JSON-RPC in, a line out. Requests
// are answered in order; each client has its own connection.
func serveMCP(c net.Conn) {
	defer func() {
		c.Close()
		mcpState.mu.Lock()
		delete(mcpState.clients, c)
		mcpState.mu.Unlock()
	}()
	r := bufio.NewReaderSize(c, 64<<10)
	for {
		line, err := r.ReadBytes('\n')
		if line = bytes.TrimSpace(line); len(line) > 0 {
			if out := answerMCP(line); len(out) > 0 {
				if _, werr := c.Write(append(out, '\n')); werr != nil {
					return
				}
			}
		}
		if err != nil {
			return
		}
	}
}

// mcpOptions connects the server to the window: open editors save before a
// write and reload the notes it changed, the person sees a toast, and web
// images download through Web.Image.
func mcpOptions() mcptools.Options {
	return mcptools.Options{
		BeforeWrite: func() {
			if app != nil {
				app.FlushEditors(time.Second)
			}
		},
		Announce: func(fx mcptools.Effects) {
			if app == nil {
				return
			}
			app.DocsReplaced(fx.Notes)
			if n := len(fx.Said); n > 0 {
				app.Toast("AI 助手" + fx.Said[n-1])
			}
		},
		FetchImage: func(ctx context.Context, url string) (string, []byte, error) {
			img, err := Web{}.Image(ctx, url)
			return img.Mime, img.Data, err
		},
	}
}

func answerMCP(line []byte) []byte {
	mcpState.mu.Lock()
	srv := mcpState.srv
	mcpState.mu.Unlock()
	if srv == nil {
		id, isRequest := requestID(line)
		return rpcError(id, isRequest, "Daily Notebook 还没有准备好，请稍后重试")
	}
	return srv.HandleLine(line)
}

// requestID reads the id of a JSON-RPC request; notifications and
// responses have none to answer.
func requestID(line []byte) (json.RawMessage, bool) {
	var m struct {
		ID     json.RawMessage `json:"id"`
		Method *string         `json:"method"`
	}
	if json.Unmarshal(line, &m) != nil || m.Method == nil || len(m.ID) == 0 {
		return nil, false
	}
	return m.ID, true
}

func rpcError(id json.RawMessage, isRequest bool, msg string) []byte {
	if !isRequest {
		return nil
	}
	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error":   map[string]any{"code": -32603, "message": msg},
	})
	return b
}

// ---------- The relay: `<app> mcp` ----------

// runMCPRelay relays stdin and stdout to the app's socket, for an MCP client
// that starts servers as commands. It returns the exit code.
func runMCPRelay() int {
	log.SetOutput(os.Stderr) // stdout is the protocol's
	log.SetPrefix("daily-notebook mcp: ")
	setupEnvironment(mygo.App)
	r := &relay{sock: mcpSocketPath(currentEnv.DataDir), out: os.Stdout, pending: map[string]bool{}}
	in := bufio.NewReaderSize(os.Stdin, 64<<10)
	for {
		line, err := in.ReadBytes('\n')
		if line = bytes.TrimSpace(line); len(line) > 0 {
			r.send(line)
		}
		if err != nil {
			r.close()
			return 0
		}
	}
}

type relay struct {
	sock string

	outMu sync.Mutex
	out   io.Writer

	mu      sync.Mutex
	conn    net.Conn
	pending map[string]bool // ids of requests sent and not yet answered
	tried   bool            // already opened the app once
}

func (r *relay) write(line []byte) {
	r.outMu.Lock()
	defer r.outMu.Unlock()
	_, _ = r.out.Write(append(line, '\n'))
}

// send passes a line to the app, connecting (and if need be opening the
// app) first. A request that can't get there is answered with an error.
func (r *relay) send(line []byte) {
	id, isRequest := requestID(line)
	for attempt := 0; attempt < 2; attempt++ {
		c, err := r.connect()
		if err != nil {
			r.write(rpcError(id, isRequest, err.Error()))
			return
		}
		r.mu.Lock()
		if isRequest {
			r.pending[string(id)] = true
		}
		r.mu.Unlock()
		if _, err := c.Write(append(line, '\n')); err == nil {
			return
		}
		r.mu.Lock()
		delete(r.pending, string(id)) // sent again below, not failed
		r.mu.Unlock()
		r.drop(c) // the app went away: connect again
	}
	r.write(rpcError(id, isRequest, "无法把请求交给 Daily Notebook"))
}

func (r *relay) connect() (net.Conn, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.conn != nil {
		return r.conn, nil
	}
	if !mcpEnabled() {
		return nil, errors.New("Daily Notebook 的 MCP 已关闭：在应用的「设置 → AI 接入」里开启")
	}
	c, err := net.DialTimeout("unix", r.sock, 2*time.Second)
	if err != nil && !r.tried {
		r.tried = true
		if lerr := launchApp(); lerr != nil {
			return nil, lerr
		}
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(250 * time.Millisecond) {
			if c, err = net.DialTimeout("unix", r.sock, 2*time.Second); err == nil {
				break
			}
		}
	}
	if err != nil {
		return nil, errors.New("无法连接 Daily Notebook：请打开应用，并确认「设置 → AI 接入」里已开启 MCP")
	}
	r.conn = c
	r.tried = false // after a restart it may open the app again
	go r.read(c)
	return c, nil
}

// read passes the app's answers on until the connection ends.
func (r *relay) read(c net.Conn) {
	in := bufio.NewReaderSize(c, 64<<10)
	for {
		line, err := in.ReadBytes('\n')
		if line = bytes.TrimSpace(line); len(line) > 0 {
			var m struct {
				ID json.RawMessage `json:"id"`
			}
			if json.Unmarshal(line, &m) == nil && len(m.ID) > 0 {
				r.mu.Lock()
				delete(r.pending, string(m.ID))
				r.mu.Unlock()
			}
			r.write(line)
		}
		if err != nil {
			r.drop(c)
			return
		}
	}
}

// drop forgets a dead connection and fails what was waiting on it: the app
// quit or restarted, and those answers will never come.
func (r *relay) drop(c net.Conn) {
	r.mu.Lock()
	if r.conn != c {
		r.mu.Unlock()
		return
	}
	r.conn = nil
	ids := r.pending
	r.pending = map[string]bool{}
	r.mu.Unlock()
	c.Close()
	for id := range ids {
		r.write(rpcError(json.RawMessage(id), true, "Daily Notebook 已退出或重启，请重试"))
	}
}

// close ends the session once the client closed stdin, after the answers
// still on their way.
func (r *relay) close() {
	r.mu.Lock()
	c := r.conn
	r.mu.Unlock()
	if c == nil {
		return
	}
	if uc, ok := c.(*net.UnixConn); ok {
		_ = uc.CloseWrite()
	}
	deadline := time.Now().Add(mcpRequestTimeout)
	for time.Now().Before(deadline) {
		r.mu.Lock()
		done := r.conn == nil || len(r.pending) == 0
		r.mu.Unlock()
		if done {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	c.Close()
}

// launchApp opens the app this binary belongs to, in the background. The dev
// build is run by `mygo dev`, which the relay can't do.
func launchApp() error {
	if currentEnv.Kind == "dev" {
		return errors.New("开发版没有在运行：先 bun run dev")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	i := strings.Index(exe, ".app/Contents/MacOS/")
	if i < 0 {
		return errors.New("Daily Notebook 没有在运行，请先打开应用")
	}
	args := []string{"-g"}
	if currentEnv.Kind == "profile" {
		args = append(args, "--env", "DN_PROFILE="+currentEnv.Profile)
	}
	args = append(args, exe[:i+len(".app")])
	if out, err := exec.Command("open", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("无法打开 Daily Notebook：%v %s", err, bytes.TrimSpace(out))
	}
	return nil
}
