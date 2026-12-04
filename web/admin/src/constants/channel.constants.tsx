// BASE_URL_INPUT_KINDS lists the channel kinds whose console form shows the
// generic Base URL input. The operator persona is a reseller who only pastes
// what a vendor handed them (base URL + key), so a field exists only where a
// vendor address is genuinely pasted: the OpenAI/Anthropic/Gemini wire kinds,
// TypeSafe when pointed at a
// non-official SystemOne endpoint. Kinds with a fixed official endpoint
// (OpenRouter, Vercel)
// or dedicated credential fields (Azure, AWS, VertexAI) get no free-form URL
// to misfill.
export const BASE_URL_INPUT_KINDS = new Set([1, 14, 24, 52, 53, 58, 59, 60, 61, 62]);

// Filling rule, identical to the Anthropic kind: leave the Base URL empty to
// hit the official endpoint, or paste the vendor's documented address as-is.
// OpenAI-family vendors expose Completions and Responses on different URLs,
// so each URL gets its own channel: Completions-shaped on kind 1,
// Responses-shaped on kind 53. The dropdown `description` stays a short
// right-aligned hint (long sentences collide with the label); the full
// guidance lives in `tip`, rendered below the form field after selection.

export const CHANNEL_OPTIONS = [
  {
    key: 1,
    text: 'OpenAI Chat Completions',
    value: 1,
    color: 'green',
    description: '官方 key / Completions 形地址',
    tip:
      '适用：OpenAI 官方 key（Base URL 留空即官方地址），或厂商文档标注「OpenAI 兼容 / Chat Completions」的地址（完整前缀填入 Base URL，含版本号，如智谱 https://open.bigmodel.cn/api/paas/v4）。覆盖 chat、embeddings、images、audio；/v1/responses 原样透传。OpenRouter 请用专属的「OpenRouter」渠道，无需填地址。注意：GPT 从 GPT-5.4 开始工具调用只兼容 Responses 线（GPT-6 系完全只认 Responses），GPT-6 模型请建「OpenAI Responses」渠道。',
  },
  {
    key: 53,
    text: 'OpenAI Responses',
    value: 53,
    color: 'green',
    description: '官方 key / Responses 形地址',
    tip:
      '适用：Responses 线地址，OpenAI 官方 key 同样适用——Base URL 留空即官方 Responses（与类型 1 透传的是同一条官方线）。厂商文档标注「Responses」的地址填完整前缀，如智谱 https://open.bigmodel.cn/api/v1。GPT 从 GPT-5.4 开始工具调用只兼容 Responses 线（GPT-6 系完全只认 Responses），GPT-6 模型的工具调用请建在本渠道。区别：53 不接 embeddings、images、audio；厂商的 Completions 与 Responses 是两条不同地址，分别建渠道（类型 1 与 53），计费额度也常常不同。',
  },
  {
    key: 14,
    text: 'Anthropic',
    value: 14,
    color: 'black',
    description: '官方 key / 兼容地址',
    tip:
      '适用：Anthropic 官方 key（Base URL 留空即官方地址 https://api.anthropic.com），或第三方 Anthropic 兼容地址（如智谱 https://open.bigmodel.cn/api/anthropic）。',
  },
  {
    key: 54,
    text: 'OpenRouter',
    value: 54,
    color: 'blue',
    description: '统一协议，无需 Base URL',
    tip:
      'OpenRouter 官方统一协议：一个地址（https://openrouter.ai/api/v1）同时服务 OpenAI Chat、OpenAI Responses、Anthropic Messages 和 SystemOne（Jev 决策）四种线，平台自动对接，只需填 OpenRouter 的 Key 并选择模型。「获取模型」按钮直接列出 OpenRouter 的全部模型，并把官方价格同步进价册（只补缺，不覆盖你改过的价）。',
  },
  {
    key: 55,
    text: 'Vercel AI Gateway',
    value: 55,
    color: 'black',
    description: 'OpenResponses，无需 Base URL',
    tip:
      'Vercel AI Gateway 官方渠道，走 OpenResponses 开放协议（openresponses.org，/v1/responses 线）。固定官方地址 https://ai-gateway.vercel.sh/v1，无需填写 Base URL；Key 填 AI Gateway 的 API Key（即 AI_GATEWAY_API_KEY）。模型名用「厂商/模型」格式（如 openai/gpt-5、anthropic/claude-sonnet-4.5），用户侧调用普通 chat 接口即可，平台自动桥接。「获取模型」按钮列出网关全部语言模型，并把官方价格同步进价册（只补缺，不覆盖你改过的价）。注意：本渠道只服务 Responses 线，embeddings / 画图 / 语音模型请建 OpenAI 兼容渠道。',
  },
  { key: 33, text: 'AWS', value: 33, color: 'black' },
  {key: 3, text: 'Azure', value: 3, color: 'olive'},
  {key: 24, text: 'Gemini', value: 24, color: 'orange'},
  {
    key: 52,
    text: 'TypeSafe',
    value: 52,
    color: 'violet',
    description: 'Jev 决策模型',
    tip:
      'TypeSafe Jev 决策模型，通过 /v1/systemone 调用。Base URL 留空即官方 https://api.typesafe.ai；指向其他实现了 SystemOne 协议的服务时，填写该服务的完整接口前缀。',
  },
  { key: 37, text: 'Cloudflare', value: 37, color: 'orange' },
  { key: 42, text: 'Google Vertex', value: 42, color: 'blue' },
  { key: 58, text: 'Google Gemini Audio', value: 58, color: 'blue' },
  { key: 59, text: 'Alibaba DashScope Audio', value: 59, color: 'orange' },
  { key: 60, text: 'Volcengine Doubao Audio', value: 60, color: 'blue' },
  { key: 61, text: 'MiniMax Audio / Video', value: 61, color: 'purple' },
  { key: 62, text: 'ElevenLabs Audio', value: 62, color: 'black' },
  { key: 56, text: 'Volcengine Ark · Seedream / Seedance', value: 56, color: 'blue' },
  { key: 46, text: 'Replicate', value: 46, color: 'blue' },
  {
    key: 57,
    text: 'Gemini CLI（订阅）',
    value: 57,
    color: 'orange',
    description: 'Google 订阅 OAuth，无需 Base URL',
    tip: '两步使用：先在「订阅账号管理」连接 Google 账号（向导选「Google 订阅（Gemini CLI）」，授权后自动完成 Code Assist 项目开通），再回到本渠道在「绑定订阅账号」里选中该账号。走 Code Assist 官方端点（https://cloudcode-pa.googleapis.com），无需填写 Base URL，Key 留空。模型填 Gemini CLI 可用模型（如 gemini-3-pro-preview、gemini-2.5-flash）。仅供个人自用，账号池共享与对外转售违反上游服务条款，风险自担。',
  },
];

// PROFILE_CHANNEL_TYPES mirrors the backend profileChannelTypes mapping: a
// subscription profile can only bind to the channel kinds its wire serves.
export const PROFILE_CHANNEL_TYPES = {
  chatgpt_plan_public: [1, 53],
  anthropic_claude_code: [14],
  gemini_cli: [57],
};

export const profileFitsChannelType = (profile, type) => {
  const kinds = PROFILE_CHANNEL_TYPES[profile];
  return Array.isArray(kinds) ? kinds.includes(type) : true;
};
