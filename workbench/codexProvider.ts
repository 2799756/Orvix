import { confirmAction } from './confirm'

export type CodexProviderPresetID = 'openai' | 'openrouter' | 'custom'
export type CodexProviderDraft = {
  Independent: boolean
  ResourceHome: string
  Profile: string
  Label: string
  BaseURL: string
  OriginalBaseURL: string
  ProviderName: string
  Model: string
  Effort: string
}
export type EditingProviderDraft = {
  EnvBinding?: string
  Profile: string
  preset: CodexProviderPresetID
  BaseURL: string
  OriginalBaseURL: string
  ProviderName: string
}
export type CommittedProviderSnapshot = {
  Profile: string
  preset: CodexProviderPresetID
  BaseURL: string
  ProviderName: string
}

// Codex API Key / 第三方 Responses 中转站常用预设。
export const codexProviderPresets: { id: CodexProviderPresetID; label: string; base: string; providerName: string; defaultLabel: string; readonlyBase: boolean }[] = [
  { id: 'openai', label: 'OpenAI 官方 API', base: 'https://api.openai.com/v1', providerName: 'OpenAI', defaultLabel: 'OpenAI API', readonlyBase: true },
  { id: 'openrouter', label: 'OpenRouter', base: 'https://openrouter.ai/api/v1', providerName: 'OpenRouter', defaultLabel: 'OpenRouter', readonlyBase: true },
  { id: 'custom', label: '自定义 Responses 中转站', base: '', providerName: '', defaultLabel: '', readonlyBase: false },
]

// 规范化接口根地址用于比较是否更换端点。
export function normalizeCodexBase(url = '') {
  return url.trim().replace(/\/+$/, '').toLowerCase()
}

// 与 Go 的 checkCodexHTTP 保持一致。域名不靠 DNS 结果豁免确认。
export function codexHTTPWarning(base: string) {
  if (!/^http:\/\//i.test(base)) return
  let url: URL
  try { url = new URL(base) } catch { return }
  if (url.username || url.password || url.search || url.hash) return
  const host = url.hostname
  if (host === 'localhost' || host === '[::1]' || /^\[f[cd][\da-f]{2}:/.test(host)) return
  if (/^\d+\.\d+\.\d+\.\d+$/.test(host)) {
    const [a, b] = host.split('.').map(Number)
    if (a === 127 || a === 10 || (a === 192 && b === 168) ||
        (a === 172 && b >= 16 && b <= 31) || (a === 100 && b >= 64 && b <= 127)) return
  }
  return confirmAction('继续使用 HTTP', '连接 ' + url.host + ' 时，HTTP 不会加密 API 密钥和对话内容。保存后，该账号的后续请求也会使用 HTTP。确认继续？', true)
}

// 根据接口地址识别对应的 Codex 服务预设。
export function detectCodexPreset(rawBase = ''): { preset: CodexProviderPresetID; base: string } {
  const norm = normalizeCodexBase(rawBase)
  if (!norm || norm === 'https://api.openai.com/v1') {
    return { preset: 'openai', base: 'https://api.openai.com/v1' }
  }
  if (norm === 'https://openrouter.ai/api/v1') {
    return { preset: 'openrouter', base: 'https://openrouter.ai/api/v1' }
  }
  return { preset: 'custom', base: rawBase.trim() }
}
