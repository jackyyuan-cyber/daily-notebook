package assistant

import (
	"context"
	"errors"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

// Reason is why a turn failed, for what the panel offers next: settings
// for a key, another try for the rest.
type Reason int

const (
	// Other is an error of the service's with no reason below; Detail has
	// what it said.
	Other Reason = iota
	// Unset: the settings name no service a question can go to.
	Unset
	NoKey
	KeyRejected
	Forbidden
	// NotFound: the service has no such model, or the address is not its API.
	NotFound
	// RateLimited covers a spent quota too.
	RateLimited
	Overloaded
	Network
	// ContextFull: the conversation no longer fits the model.
	ContextFull
	// TooManySteps: the model kept calling tools without answering.
	TooManySteps
)

var reasonText = map[Reason]string{
	Other:        "模型服务出错",
	Unset:        "还没有设置好模型服务，请到「设置 → AI 助手」完成",
	NoKey:        "还没有设置 API 密钥",
	KeyRejected:  "模型服务拒绝了 API 密钥，请在「设置 → AI 助手」重新填写",
	Forbidden:    "这个 API 密钥没有使用该模型的权限",
	NotFound:     "找不到模型或接口，请检查「设置 → AI 助手」里的模型和 API 地址",
	RateLimited:  "请求太频繁或额度已用完，请稍后再试",
	Overloaded:   "模型服务暂时不可用，请稍后再试",
	Network:      "连不上模型服务，请检查网络或 API 地址",
	ContextFull:  "对话太长了，请开始新对话",
	TooManySteps: "查了很多次还没有答完，已停止",
}

// Error is a failed turn, said so that a person can act on it.
type Error struct {
	Reason Reason
	Detail string
}

// InSettings reports whether the settings are where to fix it: the key,
// the model or the address.
func (e *Error) InSettings() bool {
	switch e.Reason {
	case Unset, NoKey, KeyRejected, Forbidden, NotFound:
		return true
	}
	return false
}

func (e *Error) Error() string {
	if e.Detail != "" {
		return reasonText[e.Reason] + "：" + e.Detail
	}
	return reasonText[e.Reason]
}

// A response's status says why it failed, on either protocol; an error
// inside a Claude stream has only its type, the status having been 200.
var (
	reasonByStatus = map[int]Reason{401: KeyRejected, 402: RateLimited, 403: Forbidden, 404: NotFound, 429: RateLimited}
	reasonByType   = map[string]Reason{
		"authentication_error": KeyRejected,
		"billing_error":        RateLimited,
		"permission_error":     Forbidden,
		"not_found_error":      NotFound,
		"rate_limit_error":     RateLimited,
		"overloaded_error":     Overloaded,
		"api_error":            Overloaded,
	}
)

// explain turns an error of a request into what Run returns: ctx's own
// when the turn was cancelled, else an *Error.
func explain(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// The Chat protocol's errors come as an *Error already.
	if said := (*Error)(nil); errors.As(err, &said) {
		return said
	}
	var api *anthropic.Error
	if !errors.As(err, &api) {
		return &Error{Reason: Network}
	}
	if r, ok := reasonByStatus[api.StatusCode]; ok {
		return &Error{Reason: r}
	}
	if r, ok := reasonByType[string(api.Type())]; ok {
		return &Error{Reason: r}
	}
	if api.StatusCode >= 500 {
		return &Error{Reason: Overloaded}
	}
	return &Error{Reason: Other, Detail: api.Message}
}
