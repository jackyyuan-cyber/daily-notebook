package assistant

// Provider is a model service the settings offer.
type Provider struct {
	ID, Name string
	Protocol Protocol
	// BaseURL is the API's address. "" is Anthropic's own on the Claude
	// protocol; on the Chat protocol it is the person's to give.
	BaseURL string
	// KeyOptional: the service may ask for no key, as one on this machine.
	KeyOptional bool
	// Models are the names to suggest before the service lists its own.
	Models []string
}

// Providers are the services, in the order the settings show them. A new
// one that speaks the Chat protocol is a line here.
var Providers = []Provider{
	{ID: "anthropic", Name: "Anthropic", Protocol: Claude,
		Models: []string{DefaultModel, "claude-sonnet-5-5", "claude-haiku-5-5", "claude-fable-5-2"}},
	{ID: "openai", Name: "OpenAI", Protocol: Chat, BaseURL: "https://api.openai.com/v1"},
	{ID: "deepseek", Name: "DeepSeek", Protocol: Chat, BaseURL: "https://api.deepseek.com/v1"},
	{ID: "dashscope", Name: "通义千问", Protocol: Chat, BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1"},
	{ID: "moonshot", Name: "Moonshot", Protocol: Chat, BaseURL: "https://api.moonshot.cn/v1"},
	{ID: "zhipu", Name: "智谱", Protocol: Chat, BaseURL: "https://open.bigmodel.cn/api/paas/v4"},
	{ID: "siliconflow", Name: "硅基流动", Protocol: Chat, BaseURL: "https://api.siliconflow.cn/v1"},
	{ID: "openrouter", Name: "OpenRouter", Protocol: Chat, BaseURL: "https://openrouter.ai/api/v1"},
	{ID: "ollama", Name: "Ollama（本机）", Protocol: Chat, BaseURL: "http://localhost:11434/v1", KeyOptional: true},
	{ID: "custom", Name: "自定义（OpenAI 兼容）", Protocol: Chat, KeyOptional: true},
}

// DefaultProvider is the one in use until another is chosen.
const DefaultProvider = "anthropic"

// ProviderByID finds a provider; "" is the default one.
func ProviderByID(id string) (Provider, bool) {
	if id == "" {
		id = DefaultProvider
	}
	for _, p := range Providers {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}
