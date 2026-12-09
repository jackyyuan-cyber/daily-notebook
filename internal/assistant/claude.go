package assistant

import (
	"context"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/param"
)

// The Claude protocol: Anthropic's Messages API, through its SDK.

const (
	claudeMaxTokens = 64000
	// claudeBriefTokens is room for the one word a check asks for.
	claudeBriefTokens = 16
)

func claudeAPI(cfg Config) anthropic.Client {
	// The key and the address are the ones in Settings and no others: a
	// variable in the environment must not send notes somewhere else.
	opts := []option.RequestOption{option.WithoutEnvironmentDefaults()}
	if cfg.APIKey != "" {
		opts = append(opts, option.WithAPIKey(cfg.APIKey))
	}
	if cfg.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(cfg.BaseURL))
	}
	return anthropic.NewClient(opts...)
}

type claudeWire struct {
	c        *Client
	messages []anthropic.MessageParam
}

func (w *claudeWire) user(lead, ask string) {
	var blocks []anthropic.ContentBlockParamUnion
	if lead != "" {
		blocks = append(blocks, anthropic.NewTextBlock(lead))
	}
	w.messages = append(w.messages, anthropic.NewUserMessage(append(blocks, anthropic.NewTextBlock(ask))...))
}

func (w *claudeWire) request(brief bool) anthropic.MessageNewParams {
	// No tools is no field, not an empty list.
	var tools []anthropic.ToolUnionParam
	for _, tool := range w.c.tools.List() {
		tools = append(tools, anthropic.ToolUnionParam{OfTool: &anthropic.ToolParam{
			Name:        tool.Name,
			Description: anthropic.String(tool.Description),
			// The schema goes as the registry wrote it, byte for byte.
			InputSchema: param.Override[anthropic.ToolInputSchemaParam](tool.InputSchema),
		}})
	}
	effort := anthropic.OutputConfigEffortMedium
	if w.c.cfg.Effort != "" {
		effort = anthropic.OutputConfigEffort(w.c.cfg.Effort)
	}
	req := anthropic.MessageNewParams{
		Model:        w.c.cfg.Model,
		MaxTokens:    claudeMaxTokens,
		System:       []anthropic.TextBlockParam{{Text: w.c.system()}},
		Tools:        tools,
		Messages:     w.messages,
		OutputConfig: anthropic.OutputConfigParam{Effort: effort},
		CacheControl: anthropic.NewCacheControlEphemeralParam(),
	}
	if brief {
		req.MaxTokens = claudeBriefTokens
	}
	return req
}

func (w *claudeWire) reply(ctx context.Context, brief bool, text func(string)) (reply, error) {
	stream := w.c.api.Messages.NewStreaming(ctx, w.request(brief))
	defer stream.Close()
	var msg anthropic.Message
	for stream.Next() {
		ev := stream.Current()
		if err := msg.Accumulate(ev); err != nil {
			return reply{}, err
		}
		if ev.Type == "content_block_delta" && ev.Delta.Type == "text_delta" && ev.Delta.Text != "" {
			text(ev.Delta.Text)
		}
	}
	if err := stream.Err(); err != nil {
		return reply{}, err
	}
	// The whole message goes back, its thinking with it: the model takes
	// its own reply only as it gave it.
	w.messages = append(w.messages, msg.ToParam())
	r := reply{model: string(msg.Model)}
	switch msg.StopReason {
	case anthropic.StopReasonEndTurn, anthropic.StopReasonStopSequence:
		r.stop = stopEnd
	case anthropic.StopReasonToolUse:
		r.stop = stopTools
		for _, block := range msg.Content {
			if block.Type == "tool_use" {
				r.calls = append(r.calls, call{id: block.ID, name: block.Name, input: block.Input})
			}
		}
	case anthropic.StopReasonMaxTokens:
		r.stop = stopCut
	case anthropic.StopReasonRefusal:
		r.stop = stopRefused
	case anthropic.StopReasonModelContextWindowExceeded:
		r.stop = stopFull
	case "":
		r.stop = stopBroken
	default:
		r.stop, r.detail = stopOther, "stop_reason "+string(msg.StopReason)
	}
	return r, nil
}

// results go back in one user message, as the API asks.
func (w *claudeWire) results(rs []result) {
	blocks := make([]anthropic.ContentBlockParamUnion, len(rs))
	for i, r := range rs {
		blocks[i] = anthropic.NewToolResultBlock(r.id, r.text, r.isError)
	}
	w.messages = append(w.messages, anthropic.NewUserMessage(blocks...))
}

func (w *claudeWire) keep(th *Thread) { th.claude = w.messages }

func (c *Client) claudeModels(ctx context.Context) ([]string, error) {
	var ids []string
	pages := c.api.Models.ListAutoPaging(ctx, anthropic.ModelListParams{})
	for pages.Next() {
		ids = append(ids, pages.Current().ID)
	}
	return ids, pages.Err()
}
