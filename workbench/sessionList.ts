import { computed, ref, type ComputedRef } from 'vue'
import type { Session } from './types'
import type { PanelState } from './panel'
import type { createServices } from './services'
import type { createApi } from './api'

const orderKey = 'orvix.sessionOrder.v1'

function readSessionOrder() {
  const order = new Map<string, number[]>()
  try {
    const stored = JSON.parse(window.localStorage?.getItem(orderKey) || '[]')
    if (Array.isArray(stored)) {
      for (const entry of stored) {
        if (!Array.isArray(entry)) continue
        const [project, ids] = entry
        if (typeof project === 'string' && Array.isArray(ids) && ids.every(Number.isSafeInteger)) order.set(project, ids)
      }
    }
  } catch { /* 存储不可用时沿用会话原始顺序 */ }
  return order
}

// 旧版会话缺少消息时间时使用创建时的毫秒编号。
export function sessionTime(s: Session) {
  const at = s.LastMessageAt || (s.ID > 1e12 ? s.ID : 0)
  if (!at) return ''
  const date = new Date(at), now = new Date()
  const minutes = Math.floor((now.getTime()-at)/60000)
  if (minutes < 1) return '刚刚'
  if (minutes < 60) return minutes + '分钟前'
  const day = new Date(now.getFullYear(), now.getMonth(), now.getDate())
  if (date >= day) return Math.floor(minutes/60) + '小时前'
  day.setDate(day.getDate()-1)
  if (date >= day) return '昨天'
  return (date.getFullYear() === now.getFullYear() ? '' : date.getFullYear() + '/') + (date.getMonth()+1) + '/' + date.getDate()
}

export function useSessionList(
  { drafts, pending, sessions, projects, query, filter, busy }: PanelState,
  { sidebarProjects, collapsed }: ReturnType<typeof createServices>,
  providers: ComputedRef<Set<number>>,
  { showToast }: ReturnType<typeof createApi>,
) {
  const sessionOrder = ref(readSessionOrder())

  // 只保存手动调整过的项目顺序，新增对话仍排在同组最前。
  function moveSession(from: Session, to: Session, after: boolean) {
    const project = from.Project
    const ids = sessions.value.filter(s => s.Project === project && !s.Detached && !s.ParentID && s.ID > 0).map(s => s.ID)
    const valid = new Set(ids)
    if (!valid.has(from.ID) || !valid.has(to.ID) || from.ID === to.ID) return
    const previous = (sessionOrder.value.get(project) || []).filter(id => valid.has(id))
    const known = new Set(previous)
    const order = [...ids.filter(id => !known.has(id)), ...previous].filter(id => id !== from.ID)
    order.splice(order.indexOf(to.ID) + Number(after), 0, from.ID)
    sessionOrder.value.set(project, order)
    try {
      window.localStorage?.setItem(orderKey, JSON.stringify([...sessionOrder.value]))
    } catch {
      showToast('会话顺序仅本次有效')
    }
  }

  // 识别未发送的正文和附件，排除等待发送回执的附件。
  function hasDraftContent(s: Session) {
    const d = drafts.value[s.ID]
    if (!d) return false
    const sent = pending.value.get(s.ID)
    return !!d.text.trim() || !!d.loading ||
      d.files.some(file => !sent?.files?.includes(file)) ||
      d.images.some(url => !sent?.images?.includes(url))
  }

  // 快照刷新只按会话状态核对当前选择，输入关键词时不自动切换对话。
  function matchesStatus(s: Session) {
    if (s.ParentID) return false
    switch (filter.value) {
      case '全部': return s.Status !== '已归档'
      case '任务': return busy(s)
      case '草稿': return hasDraftContent(s)
      default: return providers.value.has(s.ID) && s.Status === filter.value
    }
  }

  // 每次筛选只遍历一遍会话，避免每个项目和每次界面刷新都重新搜索。
  const visibleByProject = computed(() => {
    const groups = new Map<string, Session[]>()
    const keyword = query.value.trim().toLowerCase()
    const names = keyword && new Map(projects.value.map(p => [p.ID, p.Name]))
    const mode = filter.value
    for (const s of sessions.value) {
      if (!matchesStatus(s)) continue
      if (names && ![s.Title, s.Lead, s.Helper, s.Second, s.Model, s.Actual, s.ClaudeModel,
        s.AgyModel, names.get(s.Project)].join(' ').toLowerCase().includes(keyword)) continue
      const id = s.Detached ? '' : s.Project
      const rows = groups.get(id)
      if (rows) rows.push(s)
      else groups.set(id, [s])
    }
    if (mode !== '已归档') {
      for (const [project, rows] of groups) {
        const rank = new Map(sessionOrder.value.get(project)?.map((id, i) => [id, i]))
        rows.sort((a, b) => Number(!!b.Pinned) - Number(!!a.Pinned) || (rank.get(a.ID) ?? -1) - (rank.get(b.ID) ?? -1))
      }
    }
    return groups
  })

  // 空编号保留给失去项目关联的会话。
  function visible(id: string) {
    return visibleByProject.value.get(id) ?? []
  }
  // 空列表自动收起，不让临时筛选覆盖用户手动折叠的状态。
  function projectExpanded(id: string) {
    return !collapsed.value[id] && visible(id).length > 0
  }

  const detached = computed(() => visible(''))
  const filteredProjects = computed(() => {
    const q = query.value.trim().toLowerCase()
    const list = sidebarProjects.value.filter(
      p => (filter.value === '全部' && (!q || p.Name.toLowerCase().includes(q))) || visible(p.ID).length > 0,
    )
    return detached.value.length ? [...list, { ID: '', Name: '未关联项目' }] : list
  })

  return { moveSession, hasDraftContent, visible, detached, projectExpanded, filteredProjects, matchesStatus }
}
