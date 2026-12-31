import { ref } from 'vue'
import type { EnvRow } from './types'
import type { PanelState } from './panel'
const SECRET_KEY_RE = /key|token|secret|pass|pwd|auth|cookie|credential/i

export function sensitiveEnvKey(key: string) {
  return SECRET_KEY_RE.test(key)
}

// 保留服务端提供的具体原因，避免向用户展示异常类型或序列化整个错误对象。
export function errorMessage(error: unknown): string {
  const message = typeof error === 'string' ? error
    : error && typeof error === 'object' && 'message' in error && typeof error.message === 'string' ? error.message : ''
  if (message === 'Failed to fetch') return '无法连接本地服务，请检查连接后重试'
  return message.trim() || '操作未完成，请重试'
}

// 将 KEY=VALUE 多行文本解析为表格行。
export function parseEnvRows(env: string): EnvRow[] {
  const rows: EnvRow[] = []
  for (const raw of (env || '').replace(/\r\n/g, '\n').split('\n')) {
    const trimmed = raw.trim()
    if (!trimmed) continue
    const idx = trimmed.indexOf('=')
    const key = idx >= 0 ? trimmed.slice(0, idx).trim() : trimmed
    const value = idx >= 0 ? trimmed.slice(idx + 1) : ''
    rows.push({ key, value, secret: sensitiveEnvKey(key), revealed: false })
  }
  return rows
}

// 将环境变量表格行序列化为 KEY=VALUE 文本。
export function serializeEnvRows(rows: EnvRow[]): string {
  return rows
    .filter(r => r.key.trim() !== '')
    .map(r => `${r.key.trim()}=${r.value}`)
    .join('\n')
}

export { formatCompactTokens } from './tokens'

export function agentBadge(name: string) {
  if (name === 'Codex') return 'CX'
  if (name === 'Claude Code') return 'CL'
  if (name === 'Antigravity') return 'AG'
  return 'AI'
}

export function formatDuration(seconds: number) {
  if (!seconds || seconds < 0) return '0s'
  const h = Math.floor(seconds / 3600)
  const m = Math.floor((seconds % 3600) / 60)
  const s = seconds % 60
  if (h > 0) return `${h}h${m}m`
  if (m > 0) return `${m}m${s}s`
  return `${s}s`
}


// 封装同源请求、剪贴板和短时提示。
export function createApi(state: PanelState) {
  const {
    connectionState,
  } = state

  const toast = ref('')
  let toastTimer = 0

  // 统一清除过期提示，对话复制反馈缩短停留时间。
  function showToast(msg: string, inChat = false) {
    toast.value = msg
    if (typeof window.clearTimeout === 'function') window.clearTimeout(toastTimer)
    if (typeof window.setTimeout === 'function') {
      toastTimer = window.setTimeout(() => {
        if (toast.value === msg) toast.value = ''
      }, inChat ? 1500 : 2800)
    }
  }

  // HTTP JSON 工具函数（同源 Cookie 鉴权）。
  async function apiRequest<T = any>(path: string, method: 'GET' | 'POST' = 'GET', body?: unknown, signal?: AbortSignal): Promise<T> {
    const res = await fetch(path, {
      method,
      signal,
      credentials: 'same-origin',
      headers: body !== undefined ? { 'Content-Type': 'application/json' } : undefined,
      body: body !== undefined ? JSON.stringify(body) : undefined,
    })
    if (res.status === 401) {
      connectionState.value = 'unauthorized'
      throw new Error('登录令牌已失效，请按 Ctrl+Alt+D 重新打开 Orvix')
    }
    const text = await res.text()
    let data: any = {}
    if (text.trim()) {
      try {
        data = JSON.parse(text)
      } catch {
        if (!res.ok) throw new Error(text)
        throw new Error('服务器响应格式异常，请核对操作结果')
      }
    }
    if (!res.ok) {
      throw new Error(data?.error || `请求失败（HTTP ${res.status}）`)
    }
    return data as T
  }

  // 复制文本并在对应区域提示结果。
  async function copyPlainText(text: string, label = '已复制', inChat = false) {
    if (!text) return false
    try {
      await navigator.clipboard.writeText(text)
      showToast(label, inChat)
      return true
    } catch {
      showToast('复制失败，请手动选中复制', inChat)
      return false
    }
  }

  return {
    toast, showToast, apiRequest, copyPlainText,
  }
}
