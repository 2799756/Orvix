import { computed, nextTick, ref, watch } from 'vue'
import type { PanelState } from './panel'
import type { createApi } from './api'
import { standaloneChat, type Session } from './types'

type BodyHit = { ID: number; Key: string; Snippet: string; User: boolean }
type SearchMode = 'all' | 'title' | 'body'
type SearchHit = {
  id: number
  label: string
  group?: string
  archived: boolean
  parts: ReturnType<typeof titleParts>
  snippet?: ReturnType<typeof titleParts>
  user?: boolean
  run: () => void
}
const limit = 50

// 合并重复和重叠的命中区间，按原始大小写输出纯文本。
function titleParts(label: string, text: string, terms: string[]) {
  if (!terms.length) return [{ text: label, match: false }]
  const marks = new Uint8Array(label.length)
  for (const term of terms) {
    for (let i = text.indexOf(term); i >= 0; i = text.indexOf(term, i + 1)) {
      marks.fill(1, i, i + term.length)
    }
  }
  const parts = []
  for (let start = 0, end = 1; end <= label.length; end++) {
    if (marks[end] === marks[start]) continue
    parts.push({ text: label.slice(start, end), match: !!marks[start] })
    start = end
  }
  return parts
}

export function useHistorySearch(
  { saved, projects, isBrowser }: PanelState,
  { apiRequest }: ReturnType<typeof createApi>,
  open: (item: Session, keyword: string) => void,
) {
  const palette = ref(false)
  const paletteInput = ref<HTMLInputElement>()
  const search = ref('')
  const searchMode = ref<SearchMode>('all')
  const searchProject = ref('')
  const pick = ref(0)
  const searchRetry = ref(0)
  const bodyHits = ref<BodyHit[]>([])
  const searchingBody = ref(false)
  const searchFailed = ref(false)
  const projectNames = computed(() => new Map(projects.value.map(p => [p.ID, p.Name])).set(standaloneChat, '独立对话'))
  const titles = computed(() => saved.value.filter(item => !item.ParentID).map(item => ({
    item, text: (item.Title || '').toLowerCase(),
  })))
  const searchProjects = computed(() => {
    const ids = new Set(titles.value.map(row => row.item.Project))
    return [...projectNames.value].filter(([id]) => ids.has(id))
  })
  const keyword = computed(() => search.value.trim())
  const bodyURL = computed(() => {
    if (!palette.value || searchMode.value === 'title' || !keyword.value) return ''
    const scope = searchProject.value ? '&project=' + encodeURIComponent(searchProject.value) : ''
    return '/api/chat/search?q=' + encodeURIComponent(keyword.value) + scope
  })
  watch([bodyURL, searchRetry], ([url], _, cleanup) => {
    bodyHits.value = []
    searchFailed.value = false
    searchingBody.value = !!url
    if (!url) return
    const controller = new AbortController()
    const { signal } = controller
    const timer = window.setTimeout(async () => {
      try {
        const result = await apiRequest<BodyHit[]>(url, 'GET', undefined, signal)
        if (!Array.isArray(result)) throw new Error('正文搜索响应无效')
        if (!signal.aborted) bodyHits.value = result
      } catch {
        if (!signal.aborted) searchFailed.value = true
      } finally {
        if (!signal.aborted) searchingBody.value = false
      }
    }, 200)
    cleanup(() => {
      window.clearTimeout(timer)
      controller.abort()
    })
  }, { flush: 'sync' })

  const hits = computed(() => {
    const terms = [...new Set(keyword.value.toLowerCase().split(/\s+/).filter(Boolean))]
    const bodies = new Map(bodyHits.value.map(hit => [hit.ID, hit]))
    const byTitle: SearchHit[] = [], byBody: SearchHit[] = []
    for (const { item, text } of titles.value) {
      if (searchProject.value && searchProject.value !== item.Project) continue
      const titleMatch = (!terms.length || searchMode.value !== 'body') && terms.every(term => text.includes(term))
      const hit = bodies.get(item.ID)
      const body = hit && (hit.Key || '') === (item.HistoryKey || '') ? hit : undefined
      if (!titleMatch && !body) continue
      const label = item.Title || '未命名对话'
      const list = titleMatch ? byTitle : byBody
      list.push({
        id: item.ID, label, parts: titleParts(label, text, terms),
        snippet: body && titleParts(body.Snippet, body.Snippet.toLowerCase(), terms),
        user: body?.User, archived: item.Status === '已归档',
        group: item.Detached ? '原项目已移除' : projectNames.value.get(item.Project),
        run: () => open(item, body ? keyword.value : ''),
      })
      if (byTitle.length === limit) break
    }
    return [...byTitle, ...byBody].slice(0, limit)
  })

  // 快照刷新和异步正文返回时，保持键盘选中的会话。
  watch(() => palette.value ? hits.value : undefined, (rows, previous) => {
    if (!rows || !previous) return
    const selected = previous[pick.value]?.id
    const index = rows.findIndex(row => row.id === selected)
    if (index >= 0) pick.value = index
    else pick.value = Math.min(pick.value, Math.max(0, rows.length - 1))
  }, { flush: 'sync' })
  watch([search, searchProject, searchMode], () => {
    pick.value = 0
    if (palette.value) nextTick(() => paletteInput.value?.closest('.paletteCard')?.querySelector('.paletteList')?.scrollTo(0, 0))
  }, { flush: 'sync' })

  function resetSearch() {
    search.value = ''
    searchMode.value = 'all'
    searchProject.value = ''
    pick.value = 0
    if (palette.value) nextTick(() => paletteInput.value?.focus())
  }

  function chooseSearchMode(mode: SearchMode) {
    searchMode.value = mode
    paletteInput.value?.focus()
  }

  function historyKey(e: KeyboardEvent) {
    if (!hits.value.length) return
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      const count = hits.value.length
      pick.value = (pick.value + (e.key === 'ArrowDown' ? 1 : -1) + count) % count
      if (isBrowser) nextTick(() => document.querySelector('.paletteRow.chosen')?.scrollIntoView({block:'nearest'}))
    } else if (e.key === 'Enter') {
      e.preventDefault()
      const hit = hits.value[pick.value]
      if (hit) {
        palette.value = false
        hit.run()
      }
    }
  }

  return {
    palette, paletteInput, search, searchProject, searchProjects, searchMode, pick, hits,
    searchRetry, searchingBody, searchFailed, resetSearch, historyKey, chooseSearchMode,
    searchModes: { all: '全部', title: '标题', body: '正文' }, searchLimit: limit,
  }
}
