// Package mcptools is Daily Notebook's Model Context Protocol server: AI
// models and agents (Claude, Cursor…) query and change the notebook through
// its tools. It is the Go port of src/mcp (server.ts, tools.ts, markdown.ts,
// images.ts): the same tools, descriptions, schemas, results and error
// messages, working on the store directly, so an agent's change lands as the
// person's own would (the store's change notification refreshes the window).
//
// Every message is one line of JSON-RPC 2.0, as on MCP's stdio transport;
// the server keeps no state between them.
package mcptools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"daily-notebook/internal/store"
)

// Options connects the server to the app around it. Every field is optional.
type Options struct {
	// BeforeWrite runs before a tool that writes: open editors save what was
	// just typed, so the change is not overwritten by their next save.
	BeforeWrite func()
	// Announce reports what a tool call changed (even one that failed half
	// way): notes whose open editors must reload, and what to tell the
	// person ("AI 助手" + the last of Said, as a toast).
	Announce func(Effects)
	// FetchImage downloads a web image for download_images (the app's
	// Web.Image). Without it, downloads fail and the images stay web images.
	FetchImage func(ctx context.Context, url string) (mime string, data []byte, err error)
}

// Server answers MCP requests on a store.
type Server struct {
	st    *store.Store
	opts  Options
	tools []*tool
	// writing makes writes run one at a time, so two agents never interleave
	// inside one change.
	writing sync.Mutex
}

// New makes a server on st.
func New(st *store.Store, opts Options) *Server {
	s := &Server{st: st, opts: opts}
	s.tools = buildTools()
	return s
}

// Newest first; a client asking for another gets the newest.
var protocols = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

const instructions = `Daily Notebook 是一个本地优先的个人笔记应用，包含：笔记（多层文件夹、#标签、置顶、回收站）、日记（一天一篇）、待办、记账（收支流水、两级分类、月度统计）和事项预算（旅行等：计划、AA 分摊、结算）。

约定：
- 金额用十进制数字，单位为元（事项里的外币按其币种）；日期为 YYYY-MM-DD，月份为 YYYY-MM，均为本地时间。不确定今天是哪天时先调用 get_overview。
- 笔记和日记的正文读写都用 Markdown；#标签 写在正文里即可。替换正文前先读取原文，追加内容用 append_markdown 或 write_journal。
- 记账的分类可以填 key 或中文名（如「午餐」「餐饮」「工资」），不确定时用 list_categories。事项里的支出用 save_trip_expense。
- 删除笔记只是移到回收站，可以恢复；其他删除在应用里可见。
- 你做的修改会立即出现在用户的应用里，并随同步上传。`

// rpcError is a JSON-RPC error with its code.
type rpcError struct {
	code int
	msg  string
}

func (e *rpcError) Error() string { return e.msg }

// errThrown stands for a JavaScript TypeError that rejected the whole line
// (the `in` operator on a primitive): nothing is answered.
var errThrown = errors.New("thrown")

func reply(id any, result any) obj { return obj{{"jsonrpc", "2.0"}, {"id", id}, {"result", result}} }

func fail(id any, code int, message string) obj {
	return obj{{"jsonrpc", "2.0"}, {"id", id}, {"error", obj{{"code", code}, {"message", message}}}}
}

// HandleLine handles one line from the client and returns the line to send
// back (without its newline); nil for none.
func (s *Server) HandleLine(line []byte) []byte {
	raw := json.RawMessage(strings.TrimSpace(string(line)))
	if !json.Valid(raw) {
		return []byte(stringify(fail(nil, -32700, "Parse error")))
	}
	if jsonKind(raw) == 'a' {
		var items []json.RawMessage
		_ = json.Unmarshal(raw, &items)
		out := []any{}
		for _, m := range items {
			r, err := s.handle(m)
			if err != nil {
				return nil
			}
			if r != nil {
				out = append(out, r)
			}
		}
		if len(out) == 0 {
			return nil
		}
		return []byte(stringify(out))
	}
	r, err := s.handle(raw)
	if err != nil || r == nil {
		return nil
	}
	return []byte(stringify(r))
}

// handle answers one message: nil for none (a notification, a response).
func (s *Server) handle(m json.RawMessage) (any, error) {
	kind := jsonKind(m)
	if kind != 'o' && kind != 'a' {
		if jsTruthy(m) {
			return nil, errThrown
		}
		return nil, nil
	}
	var req args
	if kind == 'o' {
		req, _ = parseArgs(m)
	}
	method, hasMethod := req.get("method")
	idRaw, hasID := req.get("id")
	var id any
	if hasID {
		id = idRaw
	}
	if !hasMethod || jsonKind(method) != 's' {
		if hasID && !req.has("result") && !req.has("error") {
			return fail(id, -32600, "Invalid Request"), nil
		}
		return nil, nil
	}
	params, ok := req.get("params")
	if !ok || jsonKind(params) == 'n' {
		params = json.RawMessage("{}")
	}
	result, err := s.dispatch(rawString(method), params)
	if !hasID {
		return nil, nil
	}
	if err != nil {
		var re *rpcError
		if errors.As(err, &re) {
			return fail(id, re.code, re.msg), nil
		}
		return fail(id, -32603, err.Error()), nil
	}
	return reply(id, result), nil
}

// jsTruthy is a JSON primitive's truthiness.
func jsTruthy(v json.RawMessage) bool {
	switch jsonKind(v) {
	case 'n':
		return false
	case 's':
		return rawString(v) != ""
	case 'b':
		return string(v) == "true"
	case '0':
		f := rawFloat(v)
		return f != 0 && f == f
	}
	return true
}

func (s *Server) dispatch(method string, params json.RawMessage) (any, error) {
	var p args
	if jsonKind(params) == 'o' {
		p, _ = parseArgs(params)
	}
	switch method {
	case "initialize":
		asked := ""
		if v, ok := p.get("protocolVersion"); ok && jsonKind(v) == 's' {
			asked = rawString(v)
		}
		version := protocols[0]
		for _, x := range protocols {
			if x == asked {
				version = asked
			}
		}
		return obj{
			{"protocolVersion", version},
			{"capabilities", obj{{"tools", obj{{"listChanged", false}}}}},
			{"serverInfo", obj{{"name", "daily-notebook"}, {"title", "Daily Notebook"}, {"version", "1.0.0"}}},
			{"instructions", instructions},
		}, nil
	case "ping", "notifications/initialized", "notifications/cancelled", "notifications/roots/list_changed":
		return obj{}, nil
	case "tools/list":
		list := make([]any, len(s.tools))
		for i, t := range s.tools {
			list[i] = obj{
				{"name", t.name}, {"title", t.title}, {"description", t.description}, {"inputSchema", t.inputSchema},
				{"annotations", append(obj{{"title", t.title}}, t.annotations...)},
			}
		}
		return obj{{"tools", list}}, nil
	case "tools/call":
		name := ""
		if v, ok := p.get("name"); ok && jsonKind(v) != 'n' {
			name = rawJSString(v)
		}
		a, ok := p.get("arguments")
		if !ok || jsonKind(a) == 'n' {
			a = json.RawMessage("{}")
		}
		return s.callTool(name, a)
	}
	return nil, &rpcError{-32601, "Method not found: " + method}
}

func (s *Server) tool(name string) *tool {
	for _, t := range s.tools {
		if t.name == name {
			return t
		}
	}
	return nil
}

func (s *Server) callTool(name string, argsRaw json.RawMessage) (any, error) {
	t := s.tool(name)
	if t == nil {
		return nil, &rpcError{-32602, "Unknown tool: " + name}
	}
	if jsonKind(argsRaw) != 'o' {
		return nil, &rpcError{-32602, "arguments must be an object"}
	}
	text, isError := s.runTool(t, argsRaw)
	result := obj{{"content", []any{obj{{"type", "text"}, {"text", text}}}}}
	if isError {
		result = append(result, kv{"isError", true})
	}
	return result, nil
}

// runTool runs t on its arguments, an object, and returns the text of its
// result: the JSON it answered, or what went wrong.
func (s *Server) runTool(t *tool, argsRaw json.RawMessage) (text string, isError bool) {
	a, _ := parseArgs(argsRaw)
	if !t.reads() {
		s.writing.Lock()
		defer s.writing.Unlock()
		if s.opts.BeforeWrite != nil {
			s.opts.BeforeWrite()
		}
	}
	fx := &Effects{}
	defer func() {
		if (len(fx.Notes) > 0 || len(fx.Said) > 0) && s.opts.Announce != nil {
			s.opts.Announce(*fx)
		}
	}()
	result, err := s.run(t, a, fx)
	if err != nil {
		var te *toolError
		msg := "出错了：" + err.Error()
		if errors.As(err, &te) {
			msg = te.msg
		}
		return msg, true
	}
	return stringify2(result), false
}

// ToolInfo is a tool as a caller inside the app sees it.
type ToolInfo struct {
	Name, Title, Description string
	// InputSchema is the JSON Schema of its arguments.
	InputSchema json.RawMessage
	// Writes: the tool changes the notebook (its readOnlyHint is false).
	Writes bool
	// Removes: what it changes, it takes away (its destructiveHint).
	Removes bool
}

// Tools lists the tools for a caller inside the app, in the order MCP
// clients get them.
func (s *Server) Tools() []ToolInfo {
	out := make([]ToolInfo, len(s.tools))
	for i, t := range s.tools {
		out[i] = ToolInfo{
			Name: t.name, Title: t.title, Description: t.description,
			InputSchema: json.RawMessage(stringify(t.inputSchema)),
			Writes:      !t.reads(),
			Removes:     t.annotations.get("destructiveHint") == true,
		}
	}
	return out
}

// Call runs a tool for a caller inside the app, and returns what an MCP
// client would read. Whether a tool that writes may run is the caller's to
// settle before it calls (Tools says which do).
func (s *Server) Call(name string, args json.RawMessage) (text string, isError bool) {
	t := s.tool(name)
	if t == nil {
		return "Unknown tool: " + name, true
	}
	args = bytes.TrimSpace(args)
	if len(args) == 0 || jsonKind(args) == 'n' {
		args = json.RawMessage("{}")
	}
	if jsonKind(args) != 'o' {
		return "arguments must be an object", true
	}
	return s.runTool(t, args)
}

// run runs a tool; a panic in it is reported as an error, as a thrown
// exception was.
func (s *Server) run(t *tool, a args, fx *Effects) (result any, err error) {
	defer func() {
		if r := recover(); r != nil {
			result, err = nil, errors.New(panicText(r))
		}
	}()
	return t.run(&call{srv: s, st: s.st, a: a, fx: fx})
}

func panicText(r any) string {
	if e, ok := r.(error); ok {
		return e.Error()
	}
	if s, ok := r.(string); ok {
		return s
	}
	return "内部错误"
}

// storeWebImage downloads a web image and stores it as an attachment.
func (s *Server) storeWebImage(url string) (storedImage, error) {
	if s.opts.FetchImage == nil {
		return storedImage{}, errors.New("无法下载网络图片")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	mime, data, err := s.opts.FetchImage(ctx, url)
	if err != nil {
		return storedImage{}, err
	}
	img, err := PrepareImage(mime, data)
	if err != nil {
		return storedImage{}, err
	}
	id, err := s.st.SaveAttachment(img)
	if err != nil {
		return storedImage{}, err
	}
	return storedImage{ID: id, Width: img.Width, Height: img.Height}, nil
}
