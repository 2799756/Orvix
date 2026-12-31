// 将额度重置时间戳格式化为简洁的中文相对倒计时（保留前两级非零单位，如「45分钟后」「3小时10分后」「3天50分后」「6天22小时后」）。
export function formatResetCountdown(resetMs: number, nowMs = Date.now()): string {
  if (!(resetMs > 0) || !Number.isFinite(resetMs)) return ''
  const diff = resetMs - nowMs
  if (diff <= 0) return '已重置'
  const totalMin = Math.ceil(diff / 60_000)
  const days = Math.floor(totalMin / 1440)
  const hours = Math.floor((totalMin % 1440) / 60)
  const mins = totalMin % 60
  if (days > 0) {
    if (hours > 0) return `${days}天${hours}小时后`
    if (mins > 0) return `${days}天${mins}分后`
    return `${days}天后`
  }
  if (hours > 0) return mins > 0 ? `${hours}小时${mins}分后` : `${hours}小时后`
  return `${mins}分钟后`
}

// 精简底部状态栏中过长的官方额度窗口名（如 "Claude and GPT models weekly" → "Claude/GPT 周"），完整原名保留在悬浮提示与用量中心。
export function compactQuotaName(name = ''): string {
  const trimmed = String(name || '').trim().replace(/\s+/g, ' ')
  if (!trimmed) return ''
  let out = trimmed
    .replace(/\s+and\s+/gi, '/')
    .replace(/\s+models?\b/gi, '')
    .replace(/\s+/g, ' ')
    .trim()
  if (/^weekly$/i.test(out)) return '每周'
  if (/^daily$/i.test(out)) return '每日'
  if (/^monthly$/i.test(out)) return '每月'
  out = out
    .replace(/\s+weekly$/i, ' 周')
    .replace(/\s+daily$/i, ' 日')
    .replace(/\s+monthly$/i, ' 月')
  return out || trimmed
}

// 从显式周期或窗口名称推导额度周期时长（分钟），无法识别时返回 0。
export function parseQuotaWindowMins(name = '', explicit?: number): number {
  if (explicit && Number.isFinite(explicit) && explicit > 0) return Math.round(explicit)
  const s = name.trim().toLowerCase()
  if (!s) return 0
  if (s.includes('weekly') || s.includes('每周')) return 10080
  if (s.includes('daily') || s.includes('每日')) return 1440
  if (s.includes('hourly') || s.includes('每小时')) return 60
  const m = /(\d+)\s*(weeks?|wks?|w|days?|d|hours?|hrs?|h|mins?|minutes?|m|周|天|小时|分钟)(?![a-z])/i.exec(s)
  if (!m) return 0
  const n = Number(m[1])
  if (!Number.isFinite(n) || n <= 0) return 0
  const unit = m[2].toLowerCase()
  if (unit === 'w' || unit.startsWith('wk') || unit.startsWith('week') || unit === '周') return n * 10080
  if (unit === 'd' || unit.startsWith('day') || unit === '天') return n * 1440
  if (unit === 'h' || unit.startsWith('hr') || unit.startsWith('hour') || unit === '小时') return n * 60
  return n
}

// 将重置时间戳格式化为简洁本地时间（同年显示 M/D HH:mm，跨年补齐年份）。
export function formatResetClock(resetMs: number, nowMs: number): string {
  if (!(resetMs > 0)) return ''
  const d = new Date(resetMs)
  if (!Number.isFinite(d.getTime())) return ''
  const sameYear = d.getFullYear() === new Date(nowMs).getFullYear()
  return d.toLocaleString('zh-CN', sameYear
    ? { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false }
    : { year: 'numeric', month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false })
}

// 将最近更新时间戳（兼容秒或毫秒）格式化为简短本地时钟。
export function formatUpdatedClock(rawTs: number, nowMs: number): string {
  if (!(rawTs > 0) || !Number.isFinite(rawTs)) return ''
  const ms = rawTs < 1e12 ? rawTs * 1000 : rawTs
  const d = new Date(ms)
  if (!Number.isFinite(d.getTime())) return ''
  const now = new Date(nowMs)
  const sameDay = d.getFullYear() === now.getFullYear() && d.getMonth() === now.getMonth() && d.getDate() === now.getDate()
  return d.toLocaleString('zh-CN', sameDay
    ? { hour: '2-digit', minute: '2-digit', hour12: false }
    : { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false })
}

// 将百分比规范化为最多一位小数并去掉多余的 .0。
export function formatRemainingPct(value: number): string {
  const rounded = Math.round(value * 10) / 10
  return Number.isInteger(rounded) ? String(rounded) : rounded.toFixed(1)
}
