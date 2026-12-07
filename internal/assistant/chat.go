package assistant

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// The Chat protocol: OpenAI's Chat Completions over plain HTTP. The services
// that call themselves compatible differ in the corners, so a request
// carries only what all of them take (no token limit: each has its own
// name and ceiling for it), and a reply is read with what some leave out
// in mind (see chatWire.reply).

type chatMessage struct {
	Role string `json:"role"`
	// Content is always sent: a tool's result may be empty, and some
	// services refuse a message without the field.
	Content    string     `json:"content"`
	ToolCalls  []chatCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type chatCall struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Function chatFunc `json:"function"`
}

type chatFunc struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type chatTool struct {
	Type     string       `json:"type"`
	Function chatToolFunc `json:"function"`
}

type chatToolFunc struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

type chatRequest struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
	Tools    []chatTool    `json:"tools,omitempty"`
	Stream   bool          `json:"stream"`
	// ReasoningEffort goes only when the settings name one: a service
	// without the field may refuse it.
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
}

// chatChunk is one event of a streamed reply.
type chatChunk struct {
	Model   string `json:"model"`
	Choices []struct {
		Delta struct {
			Content   string `json:"content"`
			ToolCalls []struct {
				Index    int      `json:"index"`
				ID       string   `json:"id"`
				Function chatFunc `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Error *chatError `json:"error"`
}

// chatError is a service's error, in a response's body or inside a stream.
type chatError struct {
	Message string `json:"message"`
	Type    string `json:"type"`
	// Code is a string at OpenAI and a number at some others.
	Code any `json:"code"`
}

type chatWire struct {
	c        *Client
	messages []chatMessage
}

func (w *chatWire) user(lead, ask string) {
	// One string: some services take no list of parts.
	if lead != "" {
		ask = lead + "\n\n" + ask
	}
	w.messages = append(w.messages, chatMessage{Role: "user", Content: ask})
}

func (w *chatWire) request() chatRequest {
	listed := w.c.tools.List()
	tools := make([]chatTool, len(listed))
	for i, tool := range listed {
		tools[i] = chatTool{Type: "function", Function: chatToolFunc{
			Name: tool.Name, Description: tool.Description, Parameters: tool.InputSchema,
		}}
	}
	return chatRequest{
		Model:           w.c.cfg.Model,
		Messages:        append([]chatMessage{{Role: "system", Content: w.c.system()}}, w.messages...),
		Tools:           tools,
		Stream:          true,
		ReasoningEffort: w.c.cfg.Effort,
	}
}

// chatURL is the address of an endpoint under the API's address, which may
// have been pasted with the endpoint on it.
func (c *Client) chatURL(endpoint string) string {
	return strings.TrimSuffix(c.cfg.BaseURL, "/chat/completions") + endpoint
}

// chatDo sends a request and returns the response when the service took it.
func (c *Client) chatDo(ctx context.Context, method, endpoint string, body any) (*http.Response, error) {
	var payload io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		payload = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.chatURL(endpoint), payload)
	if err != nil {
		return nil, &Error{Reason: Network}
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 300 {
		defer res.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		var failed struct {
			Error *chatError `json:"error"`
		}
		_ = json.Unmarshal(data, &failed)
		return nil, chatFailed(res.StatusCode, failed.Error)
	}
	return res, nil
}

// chatFailed is a service's refusal as an *Error. status is 0 for an error
// inside a stream.
func chatFailed(status int, e *chatError) error {
	if e == nil {
		e = &chatError{}
	}
	if fmt.Sprint(e.Code) == "context_length_exceeded" {
		return &Error{Reason: ContextFull}
	}
	if r, ok := reasonByStatus[status]; ok {
		return &Error{Reason: r}
	}
	if status >= 500 {
		return &Error{Reason: Overloaded}
	}
	detail := e.Message
	if detail == "" && status != 0 {
		detail = fmt.Sprintf("HTTP %d", status)
	}
	return &Error{Reason: Other, Detail: detail}
}

func (w *chatWire) reply(ctx context.Context, _ bool, text func(string)) (reply, error) {
	res, err := w.c.chatDo(ctx, http.MethodPost, "/chat/completions", w.request())
	if err != nil {
		return reply{}, err
	}
	defer res.Body.Close()
	var (
		r       reply
		said    strings.Builder
		calls   []chatCall
		slot    = map[int]int{} // a call's index in the stream → in calls
		finish  string
		done    bool
		lines   = bufio.NewReader(res.Body)
		lineErr error
	)
	for lineErr == nil && !done {
		var line string
		line, lineErr = lines.ReadString('\n')
		data, ok := strings.CutPrefix(strings.TrimSpace(line), "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			done = true
			break
		}
		var chunk chatChunk
		if json.Unmarshal([]byte(data), &chunk) != nil {
			continue
		}
		if chunk.Error != nil {
			return reply{}, chatFailed(0, chunk.Error)
		}
		if chunk.Model != "" {
			r.model = chunk.Model
		}
		for _, choice := range chunk.Choices {
			if s := choice.Delta.Content; s != "" {
				said.WriteString(s)
				text(s)
			}
			for _, tc := range choice.Delta.ToolCalls {
				i, ok := slot[tc.Index]
				// A new id at an index in use is another call, from a
				// service that numbers none of them.
				if !ok || (tc.ID != "" && calls[i].ID != "" && tc.ID != calls[i].ID) {
					i = len(calls)
					slot[tc.Index] = i
					calls = append(calls, chatCall{Type: "function"})
				}
				if tc.ID != "" {
					calls[i].ID = tc.ID
				}
				calls[i].Function.Name += tc.Function.Name
				calls[i].Function.Arguments += tc.Function.Arguments
			}
			if choice.FinishReason != "" {
				finish = choice.FinishReason
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return reply{}, err
	}
	switch {
	case finish == "length":
		r.stop = stopCut
	case finish == "content_filter":
		r.stop = stopRefused
	// Some services end a reply that calls tools with "stop".
	case len(calls) > 0 && (finish == "tool_calls" || finish == "function_call" || finish == "stop" || (finish == "" && done)):
		r.stop = stopTools
	case finish == "stop" || (finish == "" && done):
		r.stop = stopEnd
	case finish == "":
		r.stop = stopBroken
	default:
		r.stop, r.detail = stopOther, "finish_reason "+finish
	}
	if r.stop == stopTools {
		for i := range calls {
			if calls[i].ID == "" {
				calls[i].ID = fmt.Sprintf("call_%d_%d", len(w.messages), i)
			}
			// What goes back to the service must be JSON it can read, and so
			// must what a tool gets.
			if !json.Valid([]byte(calls[i].Function.Arguments)) {
				calls[i].Function.Arguments = "{}"
			}
			r.calls = append(r.calls, call{id: calls[i].ID, name: calls[i].Function.Name, input: json.RawMessage(calls[i].Function.Arguments)})
		}
		w.messages = append(w.messages, chatMessage{Role: "assistant", Content: said.String(), ToolCalls: calls})
	} else {
		w.messages = append(w.messages, chatMessage{Role: "assistant", Content: said.String()})
	}
	return r, nil
}

// results go back one message a call. The protocol has no flag for a failed
// call: the text says so.
func (w *chatWire) results(rs []result) {
	for _, r := range rs {
		w.messages = append(w.messages, chatMessage{Role: "tool", ToolCallID: r.id, Content: r.text})
	}
}

func (w *chatWire) keep(th *Thread) { th.chat = w.messages }

func (c *Client) chatModels(ctx context.Context) ([]string, error) {
	res, err := c.chatDo(ctx, http.MethodGet, "/models", nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var listed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(res.Body).Decode(&listed); err != nil {
		return nil, &Error{Reason: Other, Detail: "模型列表的格式不对"}
	}
	ids := make([]string, 0, len(listed.Data))
	for _, m := range listed.Data {
		if m.ID != "" {
			ids = append(ids, m.ID)
		}
	}
	return ids, nil
}
