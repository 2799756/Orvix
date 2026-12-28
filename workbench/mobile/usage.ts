import { computed, onUnmounted, reactive, ref, type Ref } from 'vue'

export type UsageLimit = {
  agent: string
  name: string
  remaining: number
  reset: number
}

export type UsageDay = {
  date: string
  calls: number
  known: number
  input: number
  output: number
  cached: number
  total: number
}

type UsagePayload = {
  today?: unknown
  limits?: unknown
  days?: unknown
}

type UsageEnv = {
  demo: boolean
  canWrite: Ref<boolean>
  enabled: Ref<boolean>
  projectId: Ref<string>
  switchingProject: Ref<boolean>
  notice: Ref<string>
  url: (path: string, params?: Record<string, string>, proj?: string) => string
  request: (path: string, init: RequestInit) => Promise<Response>
}

function nonNeg(value: unknown): number {
  const n = Number(value)
  return Number.isFinite(n) && n > 0 ? n : 0
}

function clampPct(value: unknown): number {
  return Math.min(100, nonNeg(value))
}

function pad2(n: number): string {
  return String(n).padStart(2, '0')
}

function localDateKey(offsetDays = 0): string {
  const d = new Date()
  if (offsetDays) d.setDate(d.getDate() + offsetDays)
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`
}

function normalize(payload: UsagePayload) {
  const day = payload.today
  const today = typeof day === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(day) && Number.isFinite(Date.parse(day)) ? day : localDateKey()
  const limits: UsageLimit[] = Array.isArray(payload.limits)
    ? payload.limits
      .filter((item): item is Record<string, unknown> => !!item && typeof item === 'object')
      .map(item => ({
        agent: typeof item.agent === 'string' ? item.agent : '',
        name: typeof item.name === 'string' ? item.name : '',
        remaining: clampPct(item.remaining),
        reset: nonNeg(item.reset),
      }))
      .filter(item => !!item.agent || !!item.name)
    : []

  const days: UsageDay[] = Array.isArray(payload.days)
    ? payload.days
      .filter((item): item is Record<string, unknown> => typeof item?.date === 'string' && !!item.date)
      .map(item => ({
        date: String(item.date),
        calls: nonNeg(item.calls),
        known: nonNeg(item.known),
        input: nonNeg(item.input),
        output: nonNeg(item.output),
        cached: nonNeg(item.cached),
        total: nonNeg(item.total),
      }))
      .sort((a, b) => b.date.localeCompare(a.date))
    : []

  return { limits, days, today }
}

function demoUsage(projectId: string): { limits: UsageLimit[]; days: UsageDay[] } {
  const now = Date.now()
  if (projectId === 'Storefront') {
    return {
      limits: [
        { agent: 'Codex', name: '5 小时', remaining: 72, reset: now + 2 * 3600_000 },
      ],
      days: [
        { date: localDateKey(0), calls: 2, known: 2, input: 14200, output: 3600, cached: 8100, total: 17800 },
        { date: localDateKey(-2), calls: 4, known: 3, input: 32500, output: 7400, cached: 15200, total: 39900 },
      ],
    }
  }
  return {
    limits: [
      { agent: 'Codex', name: '5 小时', remaining: 85.5, reset: now + 3.4 * 3600_000 },
      { agent: 'Claude Code', name: '7 天', remaining: 24, reset: now + 4 * 86400_000 },
    ],
    days: [
      { date: localDateKey(0), calls: 5, known: 4, input: 48200, output: 9600, cached: 26400, total: 57800 },
      { date: localDateKey(-1), calls: 8, known: 8, input: 112400, output: 24100, cached: 68000, total: 136500 },
      { date: localDateKey(-3), calls: 3, known: 3, input: 28900, output: 6200, cached: 12000, total: 35100 },
    ],
  }
}

export function formatTokens(value: number): string {
  const n = nonNeg(value)
  if (n < 1000) return String(Math.round(n))
  if (n < 100_000) return (n / 1000).toFixed(1).replace(/\.0$/, '') + 'K'
  if (n < 1_000_000) return Math.round(n / 1000) + 'K'
  if (n < 100_000_000) return (n / 1_000_000).toFixed(2).replace(/\.?0+$/, '') + 'M'
  return (n / 1_000_000_000).toFixed(2).replace(/\.?0+$/, '') + 'B'
}

export function formatRemaining(value: number): string {
  const n = clampPct(value)
  return (Number.isInteger(n) ? String(n) : n.toFixed(1).replace(/\.0$/, '')) + '%'
}

export function formatReset(ts: number): string {
  if (!Number.isFinite(ts) || ts <= 0) return ''
  const diff = ts - Date.now()
  if (diff <= 0) return '即将重置'
  const mins = Math.ceil(diff / 60_000)
  if (mins < 60) return `${mins} 分钟后重置`
  if (mins < 24 * 60) {
    const h = Math.floor(mins / 60)
    const m = mins % 60
    return m ? `${h} 小时 ${m} 分后重置` : `${h} 小时后重置`
  }
  const d = new Date(ts)
  return `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())} 重置`
}

export function mobileUsage({ demo, canWrite, enabled, projectId, switchingProject, notice, url, request }: UsageEnv) {
  const rawLimits = ref<UsageLimit[]>([])
  const days = ref<UsageDay[]>([])
  const today = ref(localDateKey())
  // ISO dates parse as UTC, so local daylight-saving changes cannot skip a day.
  const yesterday = computed(() => new Date(Date.parse(today.value) - 86400_000).toISOString().slice(0, 10))
  const loading = ref(false)
  const loaded = ref(false)
  const error = ref('')
  const range = ref<'7d' | 'today'>('7d')

  let abortController: AbortController | undefined

  const limits = computed(() => canWrite.value ? rawLimits.value : [])
  const isEmpty = computed(() => loaded.value && !limits.value.length && !days.value.length)

  const summary = computed(() => {
    const rows = range.value === 'today' ? days.value.filter(d => d.date === today.value) : days.value
    const sum = { calls: 0, known: 0, input: 0, output: 0, cached: 0, total: 0, hasRecord: rows.length > 0 }
    for (const d of rows) {
      sum.calls += d.calls
      sum.known += d.known
      sum.input += d.input
      sum.output += d.output
      sum.cached += d.cached
      sum.total += d.total
    }
    return sum
  })

  const maxTotal = computed(() => days.value.reduce((m, d) => Math.max(m, d.total), 0))
  const maxCalls = computed(() => days.value.reduce((m, d) => Math.max(m, d.calls), 0))

  function barWidth(day: UsageDay): number {
    if (maxTotal.value > 0) return day.total > 0 ? Math.max(4, Math.round(day.total / maxTotal.value * 100)) : 0
    if (maxCalls.value > 0) return day.calls > 0 ? Math.max(4, Math.round(day.calls / maxCalls.value * 100)) : 0
    return 0
  }

  function limitTone(remaining: number): 'ok' | 'warn' | 'low' {
    if (remaining <= 10) return 'low'
    if (remaining <= 30) return 'warn'
    return 'ok'
  }

  function formatDate(date: string): string {
    return /^\d{4}-\d{2}-\d{2}$/.test(date) ? date.slice(5) : date
  }

  function dayTag(date: string): string {
    if (date === today.value) return '今天'
    if (date === yesterday.value) return '昨天'
    return ''
  }

  function resetProject() {
    abortController?.abort()
    abortController = undefined
    loading.value = false
    loaded.value = false
    error.value = ''
    rawLimits.value = []
    days.value = []
  }

  function reset() {
    resetProject()
    range.value = '7d'
  }

  onUnmounted(resetProject)

  async function load(manual = false) {
    if (!enabled.value || switchingProject.value || (manual && loading.value)) return
    const targetProject = projectId.value
    abortController?.abort()
    const controller = abortController = new AbortController()
    const timer = window.setTimeout(() => controller.abort(), 12000)
    loading.value = true
    error.value = ''
    const current = () => controller === abortController && projectId.value === targetProject
    try {
      let payload
      if (demo) {
        payload = demoUsage(targetProject)
        if (manual) notice.value = '演示用量已刷新'
      } else {
        const res = await request(url('usage', undefined, targetProject), { cache: 'no-store', signal: controller.signal })
        if (!current()) return
        payload = await res.json()
        if (!current()) return
        if (!res.ok) {
          if (typeof payload?.error !== 'string' || !payload.error) throw Error()
          error.value = payload.error
          return
        }
        if (!payload || typeof payload !== 'object' || Array.isArray(payload)) throw Error()
      }
      const parsed = normalize(payload)
      rawLimits.value = parsed.limits
      today.value = parsed.today
      days.value = parsed.days
      loaded.value = true
    } catch {
      if (current()) error.value = '用量加载失败，请重试'
    } finally {
      clearTimeout(timer)
      if (controller === abortController) {
        loading.value = false
        abortController = undefined
      }
    }
  }

  const refresh = () => { void load(true) }
  const reload = () => load()

  const usage = reactive({
    limits,
    days,
    loading,
    loaded,
    error,
    range,
    isEmpty,
    summary,
    barWidth,
    limitTone,
    formatTokens,
    formatRemaining,
    formatReset,
    formatDate,
    dayTag,
    refresh,
  })

  return { usage, reload, resetProject, reset }
}
