package types

type RelayFormat string

const (
	RelayFormatOpenAI                    RelayFormat = "openai"
	RelayFormatClaude                                = "claude"
	RelayFormatGemini                                = "gemini"
	RelayFormatOpenAIResponses                       = "openai_responses"
	RelayFormatOpenAIResponsesCompaction             = "openai_responses_compaction"
	RelayFormatOpenAIAlphaSearch                     = "openai_alpha_search"
	RelayFormatOpenAIAudio                           = "openai_audio"
	RelayFormatOpenAIImage                           = "openai_image"
	RelayFormatOpenAIRealtime                        = "openai_realtime"
	RelayFormatRerank                                = "rerank"
	RelayFormatEmbedding                             = "embedding"

	// RelayFormatVoiceClone 是 MiniMax 音色复刻专用格式：请求/响应都不是
	// OpenAI 标准结构（返回 voice_id 而非音频流），因此单独成格式。
	RelayFormatVoiceClone = "voice_clone"

	RelayFormatTask    = "task"
	RelayFormatMjProxy = "mj_proxy"
)
