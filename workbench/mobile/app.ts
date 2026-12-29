import { createApp, computed, ref, nextTick, onMounted, onUnmounted, watch, defineComponent, h, type RenderFunction } from 'vue'
import { createMarkdownStream } from '../format'
declare const __DEMO__: boolean
declare const render: RenderFunction
import { workspaceRoute, type RemoteStream } from './route'
import { usePhotos } from './photos'
import { modelPicker } from './models'
import { mobileTools, newRequestID, type ProjectOption, type Session } from './tools'
import { mobileUsage } from './usage'

const hubPath = location.pathname.match(/^\/h\/(?:server|[a-f0-9]{32})\//)?.[0].slice(0, -1) || ''
const PROJECT_STORAGE_KEY = 'orvix.mobile.project' + hubPath
const stepLabels: Record<string, string> = {
  running: '进行中', waiting: '待确认', pending: '待处理', skipped: '已跳过', done: '已完成', failed: '失败',
}

type EventDelta = {
  remove?: string[]
  upsert?: Session[]
  order?: string[]
}

// 保留已完成块的滚动位置和展开状态，手机端不请求桌面本地图片接口。
// iOS 上避免把聊天区与项目选择器串成可用上下箭头导航的表单。
const iosEditor = /iPhone|iPad|iPod/.test(navigator.userAgent) ||
  (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1)

const PlainDraft = defineComponent({
  props: { modelValue: { type: String, required: true }, placeholder: String },
  emits: ['update:modelValue'],
  setup(props, { emit }) {
    const editor = ref<HTMLElement>()
    let composing = false
    function read() {
      const el = editor.value!
      // 删除最后一个字符后，浏览器可能留下用于定位光标的换行。
      return el.childNodes.length === 1 && el.firstChild?.nodeName === 'BR' ? '' : el.innerText
    }
    function sync() {
      if (composing) return
      const text = read()
      editor.value!.toggleAttribute('data-empty', !text)
      emit('update:modelValue', text)
    }
    function restore() {
      // 只回写外部草稿变化，避免打断输入法组词、光标和撤销记录。
      if (composing || props.modelValue === read()) return
      editor.value!.textContent = props.modelValue
      editor.value!.toggleAttribute('data-empty', !props.modelValue)
    }
    onMounted(restore)
    watch(() => props.modelValue, restore, { flush: 'post' })
    return () => h('div', {
      ref: editor, class: 'plain-draft', contenteditable: 'plaintext-only',
      role: 'textbox', 'aria-multiline': 'true', 'aria-placeholder': props.placeholder,
      enterkeyhint: 'enter',
      onCompositionstart: () => { composing = true },
      onCompositionend: () => { composing = false; sync() },
      onInput: sync,
    })
  },
})

const MobileReply = defineComponent({
  props: { text: { type: String, required: true } },
  setup(props) {
    const blocks = createMarkdownStream({ previewImages: false })
    return () => h('div', { class: 'body markdown' }, blocks(props.text, 0).map((html, index) =>
      h('div', { class: 'mdStreamBlock', key: index, innerHTML: html })
    ))
  },
})

function examples(): Session[] {
  return [
    ['给结算页增加优惠券入口', 'Storefront', '待回复', '有多张可用券时，默认选优惠金额最大的一张吗？', '14:32', '把优惠券放在订单金额下面，用户可以手动换券。'],
    ['修复断线重连后消息重复', 'Orvix', '运行中', '已复现重复消息，正在验证重连后的去重逻辑。', '14:28', '切换网络后偶尔会看到两条相同的回复，帮我排查。'],
    ['优化首页图片加载', 'Storefront', '运行中', '已生成响应式图片，正在检查移动端首屏。', '14:12', '提升移动端首屏加载速度，保留图片清晰度。'],
    ['整理本周迭代记录', 'Orvix', '已完成', '已按功能、修复和已知问题整理了 12 条记录。', '13:40', '整理本周发布说明。'],
    ['检查订单接口回归', 'Storefront', '失败', '测试数据库连接超时，未写入订单数据。', '11:06', '跑一次订单接口回归。'],
    ['调整侧栏快捷键', 'Orvix', '已完成', '已验证深浅主题和键盘导航。', '昨天', '完善侧栏的键盘操作。'],
  ].map(([title, project, status, summary, time, prompt], i) => ({
    id: String(i + 1),
    title,
    project,
    status,
    summary,
    time,
    hasChanges: i === 1,
    messages: [{ role: 'user', text: prompt, time }, {
      role: 'assistant', text: i === 1 ? '' : summary, time,
      live: status === '运行中', processKey: 'demo-' + i,
      process: i === 1 ? [
        { text: '检查断线后的消息同步逻辑', status: 'done' },
        { text: '修改文件\nworkbench/mobile/app.ts', status: 'done' },
        { text: summary, status: 'done' },
        { text: '执行命令', status: 'running' },
      ] : [{ text: '检查项目文件', status: 'done' }],
    }],
  }))
}

function readSavedProject(demo: boolean): string {
  if (demo) return ''
  try {
    return localStorage.getItem(PROJECT_STORAGE_KEY) || ''
  } catch {
    return ''
  }
}

function writeSavedProject(demo: boolean, id: string) {
  if (demo) return
  try {
    if (id) localStorage.setItem(PROJECT_STORAGE_KEY, id)
    else localStorage.removeItem(PROJECT_STORAGE_KEY)
  } catch {}
}

// 直接标记渲染后的文本节点，保留 Markdown 链接、代码块和复制按钮。
function findTextRanges(body: HTMLElement, term: string) {
  const ranges: Range[] = []
  if (!term) return ranges
  const walker = document.createTreeWalker(body, NodeFilter.SHOW_TEXT)
  const pattern = new RegExp(term.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), 'giu')
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    if (node.parentElement?.closest('button')) continue
    for (const match of (node.nodeValue || '').matchAll(pattern)) {
      const range = new Range()
      range.setStart(node, match.index)
      range.setEnd(node, match.index + match[0].length)
      ranges.push(range)
      // 避免单字符搜索在超长输出中创建过多 DOM Range。
      if (ranges.length >= 1000) return ranges
    }
  }
  return ranges
}

function setup() {
  const demo = __DEMO__
  const paired = ref(demo)
  const online = ref(demo)
  const canWrite = ref(demo)
  const host = ref(demo ? 'Studio PC' : location.hostname)
  const page = ref(demo ? 'list' : 'host')
  const rows = ref<Session[]>(demo ? examples() : [])
  const id = ref('')
  const notice = ref('')
  const query = ref('')
  const filter = ref('全部')
  const projects = ref<ProjectOption[]>(demo ? [{ id: 'Orvix', name: 'Orvix' }, { id: 'Storefront', name: 'Storefront' }] : [])
  const projectId = ref(demo ? 'Orvix' : readSavedProject(demo))
  const demoProjectFilter = ref('')
  const switchingProject = ref(false)
  const invite = ref('')
  let scannedInvite = false
  const drafts = ref<Record<string, string>>({})

  const project = computed(() => projects.value.find(p => p.id === projectId.value)?.name || projects.value[0]?.name || '')
  const isChat = computed(() => projectId.value === ':chat')
  const hasStandalone = computed(() => projects.value.some(p => p.id === ':chat'))
  const projectKey = computed(() => projectId.value || project.value)
  const activeProjectChip = computed(() => demo && page.value === 'list' ? demoProjectFilter.value : projectId.value)
  const currentProjectLabel = computed(() => {
    if (demo) return projects.value.find(p => p.id === demoProjectFilter.value)?.name || '全部项目'
    return project.value || host.value
  })
  const projectMenuOpen = ref(false)
  const active = computed(() => rows.value.find(s => s.id === id.value) ?? null)

  function remoteUrl(path: string, params?: Record<string, string>, proj = projectId.value) {
    const q = new URLSearchParams()
    if (proj) q.set('project', proj)
    if (params) {
      for (const [k, v] of Object.entries(params)) {
        if (v !== undefined && v !== '') q.set(k, v)
      }
    }
    const qs = q.toString()
    return hubPath + '/remote/v1/' + path + (qs ? '?' + qs : '')
  }

  let source: RemoteStream | undefined
  const route = workspaceRoute(hubPath, () => {
    if (paired.value && !switchingProject.value && !document.hidden) stream()
  })
  let timer = 0
  let streamTimeout = 0
  let epoch = 0
  let bootAbort: AbortController | undefined
  let csrf = ''
  let pushCSRF = ''
  const waiting = ref('')
  const pinPairing = ref(false)
  const lan = ref(false)
  const needsPairing = ref(demo)
  let retries = 0
  const standalone = window.matchMedia?.('(display-mode: standalone)').matches || (navigator as Navigator & { standalone?: boolean }).standalone === true
  let expires = 0
  const homePIN = computed(() => standalone && lan.value && pinPairing.value)
  watch(invite, value => {
    if (lan.value && pinPairing.value && !scannedInvite && /^\d{8}$/.test(value)) void pair()
  })
  let cursor = ''
  const streamKey = computed(() => projectId.value + '\0' + id.value)
  const baselineKey = ref<string>()
  // 列表摘要不含模型选择，等待当前会话的详情快照后再校验。
  const detailPending = computed(() => !demo && page.value === 'detail' && baselineKey.value !== streamKey.value)
  const modelPending = computed(() => switchingProject.value || detailPending.value)
  let loadedProjectId = ''
  let resumePage = ''
  const target = new URLSearchParams(hubPath ? location.hash.slice(1) : '')
  let revealID = target.get('session') || ''
  if (revealID) projectId.value = target.get('project') || ''

  async function post(action: string, data: object, proj = projectId.value) {
    const target = action === 'pair' ? '/remote/v1/pair' : remoteUrl(action, undefined, proj)
    const headers: Record<string, string> = { 'Content-Type': 'application/json' }
    if (action !== 'pair') headers['X-CSRF-Token'] = csrf
    if (hubPath && (action === 'push' || action === 'unsubscribe')) {
      headers['X-CSRF-Token'] = pushCSRF
      return fetch('/connect/' + action, { method: 'POST', headers, body: JSON.stringify(data), signal: AbortSignal.timeout(10000) })
    }
    return route.request(target, {
      method: 'POST',
      headers,
      body: JSON.stringify(data),
      signal: AbortSignal.timeout(action === 'file' ? 120000 : 'images' in data ? 45000 : 10000),
    })
  }

  const tools = mobileTools({
    demo, active, page, online, notice, projectId, url: remoteUrl, post, request: route.request,
    resync: () => { if (paired.value && !document.hidden) void refresh(true) },
  })
  // 旧主机可能为同一轮的每个操作发一条空回复。合并相邻步骤，保留用户消息边界。
  const conversation = computed(() => {
    const messages: Session['messages'] = []
    for (const msg of [...tools.older.value, ...(active.value?.messages || [])]) {
      if (msg.role !== 'assistant') { messages.push(msg); continue }
      const text = /^执行中[.…。]*$/.test(msg.text?.trim() || '') && (msg.live || msg.process?.length) ? '' : msg.text
      const process = msg.process?.filter(step => step.text && !/^执行中[.…。]*$/.test(step.text.trim()))
      if (!text && !process?.length) continue
      const last = messages.at(-1)
      if (last?.role === 'assistant' && !last.text) {
        messages.pop()
        messages.push({ ...msg, text, process: [...(last.process || []), ...(process || [])] })
      } else messages.push({ ...msg, text, process })
    }
    return messages
  })
  const usageEnabled = computed(() => !!tools.caps.value.usage)
  const usageCtl = mobileUsage({ demo, canWrite, enabled: usageEnabled, projectId, switchingProject, notice, url: remoteUrl, request: route.request })
  const { usage } = usageCtl
  const controllable = computed(() => active.value?.canControl !== false && (!active.value?.writes || !!tools.caps.value.allowWrite))
  const maySend = computed(() => canWrite.value && controllable.value && (demo || active.value?.status !== '待回复'))
  const picker = modelPicker(demo, page, projectKey, active, maySend, canWrite, () => !!tools.caps.value.allowWrite, () => !!tools.caps.value.allowFull, () => refresh(false), modelPending)
  const { pick } = picker
  const mayAnswer = computed(() => !!tools.caps.value.respond && controllable.value && !!active.value?.approvalId && !!active.value.questions?.length)
  const mayApprove = computed(() =>
    !!tools.caps.value.approve &&
    active.value?.canControl !== false &&
    !!active.value?.approvalId &&
    !!active.value?.approval &&
    !active.value?.questions?.length
  )
  // 文字只保留在当前标签页，按主机、项目和会话隔离。图片仍只放内存。
  const draftPrefix = 'orvix.mobile.draft:' + (demo ? 'demo' : hubPath) + ':'
  const sessionDraftKey = (session: string | null) => draftPrefix + JSON.stringify([host.value, projectKey.value, session])
  const draftKey = () => sessionDraftKey(page.value === 'new' ? null : id.value)
  // 列表会随事件流更新，只在初始化时读取一次本标签页的草稿。
  try {
    for (let i = 0; i < sessionStorage.length; i++) {
      const key = sessionStorage.key(i)
      if (key?.startsWith(draftPrefix)) drafts.value[key] = sessionStorage.getItem(key) || ''
    }
  } catch {}
  function saveDraft(key: string, value: string) {
    drafts.value[key] = value
    try {
      if (value) sessionStorage.setItem(key, value)
      else sessionStorage.removeItem(key)
    } catch {
      try { sessionStorage.removeItem(key) } catch {}
    }
  }
  function clearDrafts() {
    drafts.value = {}
    try {
      for (let i = sessionStorage.length - 1; i >= 0; i--) {
        const key = sessionStorage.key(i)
        if (key?.startsWith(draftPrefix)) sessionStorage.removeItem(key)
      }
    } catch {}
  }
  const supportsPhotos = computed(() => (demo || !!tools.caps.value.images) && ['Codex', 'Antigravity'].includes(pick.current?.agent || ''))
  const attachment = usePhotos(draftKey, () => supportsPhotos.value && !tools.busy.value && !tools.pending.value, notice)
  const readyToSend = computed(() => !attachment.processing.value && (attachment.photos.value.length ? supportsPhotos.value : !!draft.value.trim()))
  function hasDraft(session: string) {
    const key = sessionDraftKey(session)
    return !!drafts.value[key]?.trim() || attachment.hasPhotos(key)
  }
  const draft = computed({
    get: () => drafts.value[draftKey()] || '',
    set: (v: string) => saveDraft(draftKey(), v),
  })
  const sessions = computed(() => rows.value.filter(s =>
    (!demo || !demoProjectFilter.value || s.project === demoProjectFilter.value) &&
    (filter.value === '全部' || s.status === filter.value) &&
    [s.title, s.project, s.summary].join(' ').toLowerCase().includes(query.value.trim().toLowerCase())
  ).sort((a, b) => Number(b.status === '待回复') - Number(a.status === '待回复')))
  const tabs = ['全部', '运行中', '待回复', '已完成', '失败', '已停止']

  function displayTime(value: string) {
    if (!/^\d{2}-\d{2} \d{2}:\d{2}$/.test(value)) return value
    const now = new Date()
    const today = [now.getMonth() + 1, now.getDate()].map(n => String(n).padStart(2, '0')).join('-')
    return value.startsWith(today) ? value.slice(-5) : value.slice(0, 5)
  }

  const tones: Record<string, string> = { '运行中': 'running', '已完成': 'done', '待回复': 'waiting', '失败': 'failed' }
  const tone = (status: string) => tones[status] || 'stopped'
  function diffTone(line: string) {
    if (line.startsWith('+++') || line.startsWith('---')) return 'diff-meta'
    if (line.startsWith('+')) return 'diff-add'
    if (line.startsWith('-')) return 'diff-del'
    if (line.startsWith('@@')) return 'diff-hunk'
    return ''
  }

  const replyInput = ref<HTMLTextAreaElement>()
  const nativeFieldSizing = typeof CSS !== 'undefined' && typeof CSS.supports === 'function' && CSS.supports('field-sizing', 'content')
  function growDraft() {
    if (nativeFieldSizing) return
    const el = replyInput.value
    if (!el) return
    el.style.height = 'auto'
    el.style.height = Math.min(el.scrollHeight, 132) + 'px'
  }
  watch([draft, page, id], () => { if (!nativeFieldSizing) void nextTick(growDraft) })

  const stickyNotices = new Set(['连接中断，正在重新连接', '主机暂时离线，正在重试'])
  let noticeTimer = 0
  watch(notice, value => {
    clearTimeout(noticeTimer)
    noticeTimer = 0
    if (!value || stickyNotices.has(value)) return
    const delay = /失败|拒绝|取消|超时|不可用|超过|无效|请|异常|停用/.test(value) ? 4200 : 2400
    noticeTimer = window.setTimeout(() => {
      if (notice.value === value) notice.value = ''
    }, delay)
  })
  onUnmounted(() => clearTimeout(noticeTimer))

  const searching = ref(false)
  const searchInput = ref<HTMLInputElement>()
  const feed = ref<HTMLElement>()
  let scrollTop = 0
  const showScrollDown = ref(false)
  const selectedMsg = ref('')
  const pullY = ref(0)

  const finding = ref(false)
  const findInput = ref<HTMLInputElement>()
  const findQuery = ref('')
  const hitIndex = ref(0)
  const hits = computed(() => {
    const term = findQuery.value.trim().toLowerCase()
    if (!term) return []
    return conversation.value.flatMap((msg, i) => msg.text?.toLowerCase().includes(term) ? [i] : [])
  })
  const currentHit = computed(() => hits.value[hitIndex.value])
  function toggleFind() {
    finding.value = !finding.value
    selectedMsg.value = ''
    findQuery.value = ''
    if (finding.value) void nextTick(() => findInput.value?.focus())
  }
  function moveHit(step: number) {
    const count = hits.value.length
    if (count) hitIndex.value = (hitIndex.value + step + count) % count
  }
  watch([page, id], () => { if (finding.value) toggleFind() })
  watch(findQuery, () => { hitIndex.value = 0 })
  watch(() => hits.value.length, count => {
    if (hitIndex.value >= count) hitIndex.value = 0
  })
  const hitText = computed(() => currentHit.value === undefined ? '' : conversation.value[currentHit.value]?.text)
  watch([currentHit, findQuery, hitText], ([index, query], [oldIndex, oldQuery], onCleanup) => {
    if (index === undefined) return
    const body = document.querySelector<HTMLElement>('#messages .find-hit .body')
    if (!body) return
    const ranges = findTextRanges(body, query.trim())
    if (ranges.length && typeof Highlight !== 'undefined' && CSS.highlights) {
      CSS.highlights.set('message-match', new Highlight(...ranges))
      onCleanup(() => CSS.highlights.delete('message-match'))
    }
    // 流式回复更新时刷新标记，保留用户正在阅读的位置。
    if (index === oldIndex && query === oldQuery) return
    const box = document.getElementById('messages')
    const rect = ranges[0]?.getBoundingClientRect()
    if (box && rect?.height) {
      box.scrollTop += rect.top - box.getBoundingClientRect().top - (box.clientHeight - rect.height) / 2
    } else body.scrollIntoView({ block: 'center' })
  }, { flush: 'post' })

  function reuseMessage(text: string, quote = false) {
    if (!maySend.value || !text || tools.busy.value || tools.pending.value) return
    const insert = quote ? text.replace(/\r\n?/g, '\n').replace(/^/gm, '> ') + '\n\n' : text
    draft.value = draft.value ? draft.value + '\n' + insert : insert
    selectedMsg.value = ''
    if (finding.value) toggleFind()
    void nextTick(() => {
      const editor = document.querySelector<HTMLElement>('.reply [aria-label="回复任务"]')
      if (!editor) return
      editor.focus()
      if (editor instanceof HTMLTextAreaElement) editor.setSelectionRange(editor.value.length, editor.value.length)
      else window.getSelection()?.collapse(editor, editor.childNodes.length)
      editor.scrollTop = editor.scrollHeight
    })
  }

  function pushSubHistory() {
    try {
      if (history.state?.orvix !== 'sub') history.pushState({ orvix: 'sub' }, '')
    } catch {}
  }
  function clearSubHistory() {
    try {
      if (history.state?.orvix === 'sub') history.replaceState({ orvix: 'list' }, '')
    } catch {}
  }
  watch(() => [attachment.preview.value, pick.open, projectMenuOpen.value, !!tools.changes.value, searching.value] as const, ([pv, po, pm, ch, sr]) => {
    if (pv || po || pm || ch || sr) pushSubHistory()
  })
  watch(projectMenuOpen, open => {
    if (open) void nextTick(() => document.querySelector<HTMLElement>('.project-sheet')?.focus({ preventScroll: true }))
  })
  function handlePopState() {
    if (attachment.preview.value) {
      attachment.preview.value = ''
      if (page.value !== 'list' || searching.value) pushSubHistory()
      return
    }
    if (pick.open) {
      pick.close()
      if (page.value !== 'list') pushSubHistory()
      return
    }
    if (projectMenuOpen.value) {
      projectMenuOpen.value = false
      if (page.value !== 'list') pushSubHistory()
      return
    }
    if (finding.value) { toggleFind(); pushSubHistory(); return }
    if (page.value === 'detail' && tools.changes.value) {
      tools.changes.value = null
      pushSubHistory()
      return
    }
    if (page.value !== 'list' && paired.value) {
      go('list')
      return
    }
    if (page.value === 'list' && searching.value) {
      searching.value = false
      query.value = ''
    }
  }
  window.addEventListener('popstate', handlePopState)
  onUnmounted(() => window.removeEventListener('popstate', handlePopState))

  let edgeOrigin: { x: number; y: number } | null = null
  function edgeStart(event: TouchEvent) {
    if (event.touches.length !== 1 || attachment.preview.value || pick.open || projectMenuOpen.value) { edgeOrigin = null; return }
    const t = event.touches[0]
    edgeOrigin = t.clientX <= 28 && paired.value && page.value !== 'list' ? { x: t.clientX, y: t.clientY } : null
  }
  function edgeEnd(event: TouchEvent) {
    if (!edgeOrigin || !event.changedTouches.length) { edgeOrigin = null; return }
    const t = event.changedTouches[0]
    const dx = t.clientX - edgeOrigin.x
    const dy = Math.abs(t.clientY - edgeOrigin.y)
    edgeOrigin = null
    if (dx >= 68 && dy < dx * 0.6) {
      if (finding.value) toggleFind()
      else if (page.value === 'detail' && tools.changes.value) tools.changes.value = null
      else if (page.value !== 'list' && paired.value) go('list')
    }
  }

  let pullStartY: number | null = null
  function pullStart(event: TouchEvent) {
    if (event.touches.length !== 1 || searching.value || switchingProject.value || (feed.value?.scrollTop || 0) > 0) {
      pullStartY = null
      return
    }
    pullStartY = event.touches[0].clientY
  }
  function pullMove(event: TouchEvent) {
    if (pullStartY === null || event.touches.length !== 1) return
    if ((feed.value?.scrollTop || 0) > 0) { pullStartY = null; pullY.value = 0; return }
    const dy = event.touches[0].clientY - pullStartY
    pullY.value = dy > 6 ? Math.min(68, Math.round((dy - 6) * 0.45)) : 0
  }
  function pullEnd() {
    const trigger = pullY.value >= 48
    pullStartY = null
    pullY.value = 0
    if (trigger) void refresh(true)
  }
  function pullCancel() {
    pullStartY = null
    pullY.value = 0
  }

  let sheetOrigin: { x: number; y: number } | null = null
  function sheetStart(event: TouchEvent) {
    if (event.touches.length !== 1) { sheetOrigin = null; return }
    sheetOrigin = { x: event.touches[0].clientX, y: event.touches[0].clientY }
  }
  function sheetEnd(event: TouchEvent) {
    if (!sheetOrigin || !event.changedTouches.length) { sheetOrigin = null; return }
    const dy = event.changedTouches[0].clientY - sheetOrigin.y
    const dx = Math.abs(event.changedTouches[0].clientX - sheetOrigin.x)
    sheetOrigin = null
    if (dy >= 52 && dx < dy * 0.7) {
      if (projectMenuOpen.value) projectMenuOpen.value = false
      else pick.close()
    }
  }

  function onMessagesScroll() {
    const el = document.getElementById('messages')
    showScrollDown.value = !!el && el.scrollHeight - el.clientHeight - el.scrollTop > 140
  }

  const downloading = new Set<string>()
  async function downloadFile(path: string) {
    const session = streamKey.value
    const key = session + '\0' + path
    if (downloading.has(key)) return
    downloading.add(key)
    notice.value = '正在读取文件…'
    try {
      const binary = tools.caps.value.fileDownloads
      const response = await post(binary ? 'file' : 'text-file', { path })
      if (!response.ok) {
        const data = await response.json().catch(() => ({}))
        if (session === streamKey.value) notice.value = data.error || '无法下载文件'
        return
      }
      let blob: Blob
      if (binary) {
        blob = (await response.blob()).slice(0, undefined, 'application/octet-stream')
      } else {
        const data = await response.json()
        if (typeof data.text !== 'string') throw Error()
        blob = new Blob([data.text], { type: 'text/plain;charset=utf-8' })
      }
      if (session !== streamKey.value || !paired.value) return
      const link = document.createElement('a')
      link.href = URL.createObjectURL(blob)
      link.download = path.split('/').pop() || 'download.txt'
      document.body.appendChild(link)
      link.click()
      link.remove()
      setTimeout(() => URL.revokeObjectURL(link.href), 30000)
      notice.value = '已请求下载 ' + link.download
    } catch {
      if (session === streamKey.value) notice.value = '下载失败，请检查连接后重试'
    } finally {
      downloading.delete(key)
    }
  }

  function tapMessage(key: string, text: string, event: MouseEvent) {
    if (!text) return
    const target = event.target as Element | null
    const button = target?.closest<HTMLButtonElement>('.markdown button')
    if (button) {
      const { copyCode, toggleCode, projectFile, localFile, conversation } = button.dataset
      const file = projectFile ?? localFile
      if (file && (tools.caps.value.fileDownloads || /\.txt$/i.test(file) && tools.caps.value.textFiles)) {
        void downloadFile(file)
      } else if (toggleCode) {
        const collapsed = button.closest('.codeBlock')?.classList.toggle('isCollapsed')
        button.textContent = collapsed ? `展开全部 (${toggleCode} 行)` : '收起'
      } else if (button.classList.contains('tableCopyBtn')) {
        const table = button.closest('.mdTableBlock')?.querySelector('table')
        if (table) void copyText(Array.from(table.rows, row =>
          Array.from(row.cells, cell => cell.textContent).join('\t')).join('\n'))
      } else {
        const value = copyCode ?? projectFile ?? localFile ?? conversation
        if (value !== undefined) void copyText(value)
      }
      return
    }
    if (target?.closest('details, summary, button, a')) return
    if (window.getSelection?.()?.toString()) return
    selectedMsg.value = selectedMsg.value === key ? '' : key
  }

  async function copyText(text: string) {
    selectedMsg.value = ''
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(text)
      } else {
        const ta = document.createElement('textarea')
        ta.value = text
        ta.style.position = 'fixed'
        ta.style.opacity = '0'
        document.body.appendChild(ta)
        ta.select()
        try {
          if (!document.execCommand('copy')) throw new Error('copy failed')
        } finally {
          ta.remove()
        }
      }
      notice.value = '已复制'
    } catch {
      notice.value = '复制失败，请长按正文手动复制'
    }
  }

  function toggleSearch() {
    projectMenuOpen.value = false
    searching.value = !searching.value
    if (searching.value) void nextTick(() => searchInput.value?.focus())
    else query.value = ''
  }
  function setFilter(tab: string) {
    filter.value = tab
    if (feed.value) feed.value.scrollTop = 0
  }

  function resetStreamBaseline() {
    cursor = ''
    baselineKey.value = undefined
  }

  function close() {
    epoch++
    clearTimeout(timer)
    clearTimeout(streamTimeout)
    bootAbort?.abort()
    bootAbort = undefined
    source?.close()
    source = undefined
  }

  function reset() {
    close()
    resetStreamBaseline()
    paired.value = online.value = false
    needsPairing.value = true
    if (lan.value) pinPairing.value = true
    switchingProject.value = false
    if (!demo) {
      canWrite.value = false
      tools.clear()
      writeSavedProject(demo, '')
    }
    rows.value = []
    clearDrafts()
    attachment.clearPhotos()
    picker.reset()
    usageCtl.reset()
    id.value = query.value = csrf = waiting.value = invite.value = resumePage = loadedProjectId = ''
    projectId.value = ''
    demoProjectFilter.value = ''
    projects.value = []
    projectMenuOpen.value = false
    searching.value = false
    filter.value = '全部'
    scrollTop = 0
    revealID = ''
    page.value = 'host'
  }

  function bottom(smooth = false) {
    void nextTick(() => {
      const el = document.getElementById('messages')
      if (!el) return
      if (smooth && typeof el.scrollTo === 'function') el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' })
      else el.scrollTop = el.scrollHeight
      showScrollDown.value = false
    })
  }

  function applyUpdates(updates: Session[], targetKey: string, nextCursor: string, isSnapshot: boolean) {
    const el = document.getElementById('messages')
    const follow = !el || el.scrollHeight - el.clientHeight - el.scrollTop < 64
    if (notice.value === '连接中断，正在重新连接' || notice.value === '主机暂时离线，正在重试') notice.value = ''
    if (isSnapshot) {
      baselineKey.value = targetKey
      cursor = nextCursor
    } else if (nextCursor) {
      cursor = nextCursor
    }
    rows.value = updates
    if (resumePage) { page.value = resumePage; resumePage = '' }
    online.value = true
    retries = 0
    if (revealID && page.value === 'list' && updates.some(row => row.id === revealID)) {
      openSession(revealID)
      return
    }
    if (page.value === 'detail' && !active.value) {
      go('list')
      notice.value = '会话已不可用'
      return
    }
    if (follow && !finding.value) bottom()
  }

  function applyDelta(raw: string, eventId: string, targetKey: string) {
    if (baselineKey.value !== targetKey) {
      resetStreamBaseline()
      stream()
      return
    }
    let delta: EventDelta
    try {
      delta = JSON.parse(raw)
    } catch {
      resetStreamBaseline()
      stream()
      return
    }
    const map = new Map<string, Session>(rows.value.map(s => [s.id, s]))
    if (Array.isArray(delta.remove)) {
      for (const rid of delta.remove) map.delete(rid)
    }
    if (Array.isArray(delta.upsert)) {
      for (const row of delta.upsert) {
        if (row && row.id) map.set(row.id, row)
      }
    }
    let next: Session[]
    if (Array.isArray(delta.order)) {
      if (delta.order.some(oid => !map.has(oid))) {
        resetStreamBaseline()
        stream()
        return
      }
      const seen = new Set<string>()
      next = []
      for (const oid of delta.order) {
        if (seen.has(oid)) continue
        seen.add(oid)
        const item = map.get(oid)
        if (item) next.push(item)
      }
      for (const [oid, item] of map) {
        if (!seen.has(oid)) next.push(item)
      }
    } else {
      next = [...map.values()]
    }
    applyUpdates(next, targetKey, eventId || cursor, false)
  }

  function stream() {
    close()
    const targetKey = streamKey.value
    const canResume = !!cursor && baselineKey.value === targetKey
    if (!canResume) {
      resetStreamBaseline()
    }
    const params: Record<string, string> = {}
    if (id.value) params.session = id.value
    if (canResume) params.cursor = cursor
    const conn = source = route.events(remoteUrl('events', params))
    // 浏览器在半开连接上可能永远不触发 error。首帧与后续心跳分别计时。
    const arm = (ms = 35000) => {
      clearTimeout(streamTimeout)
      streamTimeout = window.setTimeout(() => {
        if (source !== conn || document.hidden) return
        online.value = false
        notice.value = '连接中断，正在重新连接'
        route.stop()
        void refresh(true)
      }, ms)
    }
    arm(12000)
    conn.addEventListener('heartbeat', () => {
      if (source === conn && baselineKey.value === targetKey) arm()
    })
    conn.addEventListener('snapshot', event => {
      if (source !== conn) return
      const me = event as MessageEvent
      let updates: Session[]
      try {
        updates = JSON.parse(me.data)
      } catch {
        return
      }
      if (!Array.isArray(updates)) return
      arm()
      applyUpdates(updates, targetKey, me.lastEventId || '', true)
    })
    conn.addEventListener('delta', event => {
      if (source !== conn) return
      const me = event as MessageEvent
      arm()
      applyDelta(me.data, me.lastEventId || '', targetKey)
    })
    conn.onerror = () => {
      if (source !== conn) return
      close()
      online.value = false
      notice.value = '连接中断，正在重新连接'
      reconnect(2000)
    }
  }

  function newChat() {
    if (!hasStandalone.value || !canWrite.value || switchingProject.value) return
    switchProject(':chat')
    go('new')
  }

  function switchProject(nextId: string) {
    if (demo) {
      if (page.value === 'list') {
        demoProjectFilter.value = demoProjectFilter.value === nextId ? '' : nextId
        if (nextId) projectId.value = nextId
        if (feed.value) feed.value.scrollTop = 0
      } else {
        projectId.value = nextId
        if (page.value === 'usage') void usageCtl.reload()
      }
      return
    }
    if (!nextId || (nextId === projectId.value && !switchingProject.value && loadedProjectId === nextId)) return
    close()
    resetStreamBaseline()
    projectId.value = nextId
    writeSavedProject(demo, nextId)
    switchingProject.value = true
    rows.value = []
    id.value = ''
    revealID = ''
    scrollTop = 0
    query.value = ''
    filter.value = '全部'
    searching.value = false
    if (page.value === 'detail') page.value = 'list'
    tools.resetProject()
    picker.resetProject()
    usageCtl.resetProject()
    notice.value = ''
    void refresh(true, { explicitProject: true })
  }

  function chooseProject(nextId: string) {
    projectMenuOpen.value = false
    switchProject(nextId)
  }

  function go(to: string) {
    if ((!paired.value && to !== 'host') || (to === 'new' && !canWrite.value)) return
    resumePage = revealID = ''
    projectMenuOpen.value = false
    selectedMsg.value = ''
    showScrollDown.value = false
    pullY.value = 0
    if (page.value === 'list') scrollTop = feed.value?.scrollTop || 0
    page.value = to
    if (to === 'list') {
      if (!searching.value) clearSubHistory()
      void nextTick(() => { if (feed.value) feed.value.scrollTop = scrollTop })
    } else if (paired.value) {
      pushSubHistory()
    }
    if (to === 'new') void nextTick(() => document.querySelector<HTMLElement>('#m-new-prompt')?.focus())
    notice.value = ''
    if (to !== 'detail') id.value = ''
    if (!demo && paired.value && !switchingProject.value) stream()
  }

  function openSession(key: string) {
    id.value = key
    go('detail')
    bottom()
  }

  function openUsage() {
    if (!paired.value || !tools.caps.value.usage) return
    go('usage')
    void usageCtl.reload()
  }

  function send() {
    const pictures = attachment.photos.value
    const original = draft.value.trim()
    const text = original || (pictures.length ? '请分析所附图片。' : '')
    const selection = picker.selection.value
    if (!paired.value || !online.value || switchingProject.value || !readyToSend.value || !canWrite.value || pick.loading || pick.error || pick.open || (pick.visible && !selection)) return
    if (!demo) {
      const item = active.value
      const isNew = page.value === 'new'
      const key = draftKey()
      const editKey = picker.key.value
      if (!isNew && (detailPending.value || !maySend.value || !item || item.status === '运行中')) return
      const payload: Record<string, unknown> = { text, id: item?.id || '', version: item?.version || '' }
      if (pictures.length) payload.images = pictures
      // 自动编辑需显式发送，否则 Linux 会按旧版受限写入策略拒绝命令。
      if (selection) payload.selection = pick.advanced && pick.mode === 'accept-edits' && pick.modes.includes(pick.mode)
        ? { ...selection, mode: pick.mode }
        : selection
      ;(document.activeElement as HTMLElement | null)?.blur?.()
      void tools.command(isNew ? 'new' : 'send', payload, result => {
        attachment.sentPhotos(key, pictures)
        if ((drafts.value[key] || '').trim() === original) saveDraft(key, '')
        picker.accepted(editKey)
        if (isNew && page.value === 'new') {
          query.value = ''
          filter.value = '全部'
          searching.value = false
          scrollTop = 0
          go('list')
          if (rows.value.some(row => row.id === result)) openSession(result)
          else revealID = result
        } else if (active.value?.id === item?.id) bottom()
      })
      return
    }
    const time = new Date().toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit' })
    let item = active.value
    if (page.value === 'new') {
      item = { id: String(Date.now()), title: text.slice(0, 32), project: project.value, status: '运行中', summary: '', time, messages: [] }
      rows.value.unshift(item)
    }
    if (!item || (item.status === '运行中' && item.messages.length)) return
    if (selection) {
      item.selection = { ...selection }
      item.writes = selection.write
    }
    picker.accepted(picker.key.value)
    attachment.sentPhotos(draftKey(), pictures)
    draft.value = ''
    ;(document.activeElement as HTMLElement | null)?.blur?.()
    item.messages.push({ role: 'user', text: pictures.length ? '〔附图 ' + pictures.length + ' 张〕\n' + text : text, time })
    item.status = '运行中'
    item.time = time
    item.summary = '演示任务已接收，未调用模型'
    item.messages.push({ role: 'assistant', text: item.summary, time, live: true,
      processKey: 'demo-turn-' + item.messages.length, process: [{ text: '检查任务内容', status: 'running' }] })
    query.value = ''
    filter.value = '全部'
    searching.value = false
    scrollTop = 0
    openSession(item.id)
  }

  // 停止按会话和轮次单独加锁，发送回执丢失时也能停止已在运行的任务。
  const stopping = ref(new Set<string>())
  const stopKey = computed(() => streamKey.value + '\0' + active.value?.version)
  const stopDisabled = computed(() => !online.value || detailPending.value || stopping.value.has(stopKey.value))
  const canStop = computed(() => canWrite.value && controllable.value &&
    (active.value?.status === '运行中' || active.value?.status === '待回复'))
  async function stop() {
    if (!active.value || stopDisabled.value || !canStop.value || !confirm('停止当前任务？')) return
    if (!demo) {
      const key = stopKey.value
      const requestId = newRequestID()
      stopping.value.add(key)
      try {
        const res = await post('commands', { action: 'stop', id: active.value.id, version: active.value.version, requestId })
        const out = await res.json().catch(() => ({}))
        if (stopKey.value !== key || !canStop.value) return
        notice.value = res.ok ? '已提交停止请求' : out.error || '停止失败，正在刷新会话'
      } catch {
        if (stopKey.value === key && canStop.value) notice.value = '停止结果待确认，正在刷新会话'
      } finally {
        stopping.value.delete(key)
        if (stopKey.value === key && canStop.value && !document.hidden) void refresh(true)
      }
      return
    }
    active.value.approvalId = ''
    active.value.status = '已停止'
    const last = active.value.messages.at(-1)
    if (last?.live) {
      last.live = false
      for (const step of last.process || []) if (step.status === 'running') step.status = 'skipped'
    }
    active.value.summary = '已手动停止'
  }

  function reconnect(defaultDelay: number) {
    if (document.hidden) return
    const delay = lan.value ? [0, 1000, 2000, 5000][Math.min(retries++, 3)] : defaultDelay
    timer = window.setTimeout(() => void refresh(false), delay)
  }

  async function refresh(full = false, opts?: { explicitProject?: boolean }) {
    if (demo) { notice.value = '演示数据已刷新'; return }
    close()
    if (full) resetStreamBaseline()
    const seq = epoch
    const requestedProject = projectId.value
    const controller = bootAbort = new AbortController()
    const timeoutId = window.setTimeout(() => controller.abort(), lan.value && !full ? 4000 : 10000)
    try {
      const began = performance.now()
      let res = await fetch(remoteUrl('bootstrap', undefined, requestedProject), { cache: 'no-store', signal: controller.signal })
      if (seq !== epoch) return
      let fellBack = false
      if ((res.status === 403 || res.status === 404) && requestedProject) {
        res = await fetch(hubPath + '/remote/v1/bootstrap', { cache: 'no-store', signal: controller.signal })
        if (seq !== epoch) return
        fellBack = res.ok
        if (fellBack) revealID = ''
      }
      if (!hubPath && (res.ok || res.status === 401 || res.status === 403)) lan.value = res.headers?.get?.('X-Orvix-LAN') === '1'
      if (res.status === 401 || res.status === 403) {
        switchingProject.value = false
        clearDrafts()
        if (hubPath) { location.replace('/'); return }
        needsPairing.value = true
        pinPairing.value = res.headers?.get?.('X-Orvix-Pairing') === 'pin'
        const code = res.headers?.get?.('X-Orvix-Verify')
        if (scannedInvite && invite.value && !code && !waiting.value) { await pair(); return }
        const wasWaiting = !!waiting.value
        if (pinPairing.value) waiting.value = code || ''
        if (waiting.value && (code || Date.now() < expires)) {
          notice.value = ''
          timer = window.setTimeout(() => void refresh(false), 2000)
        } else {
          const expired = wasWaiting || paired.value
          if (expired) reset()
          notice.value = wasWaiting ? '配对已取消或超时，请重新获取配对码' : expired ? '此窗口的授权已结束' : ''
        }
        return
      }
      if (!res.ok) throw Error()
      const data = await res.json()
      if (seq !== epoch) return
      scannedInvite = false
      host.value = data.host
      csrf = data.csrf
      const incomingProjects: ProjectOption[] = Array.isArray(data.projects) && data.projects.length
        ? data.projects
          .filter((p: unknown): p is { id: string; name: string } => !!p && typeof p === 'object' && typeof (p as { id?: unknown }).id === 'string')
          .map((p: { id: string; name?: string }) => ({ id: p.id, name: String(p.name || p.id) }))
        : (data.project ? [{ id: typeof data.projectId === 'string' ? data.projectId : '', name: String(data.project) }] : [])
      projects.value = incomingProjects
      const nextProjectId = typeof data.projectId === 'string' && data.projectId
        ? data.projectId
        : (incomingProjects[0]?.id || '')
      const projectChanged = loadedProjectId !== '' && loadedProjectId !== nextProjectId
      if (requestedProject === ':chat' && nextProjectId !== requestedProject && page.value === 'new') {
        page.value = 'list'
        notice.value = '独立对话暂不可用'
      }
      projectId.value = nextProjectId
      loadedProjectId = nextProjectId
      writeSavedProject(demo, nextProjectId)
      if (projectChanged) {
        resetStreamBaseline()
        rows.value = []
        tools.resetProject()
        usageCtl.resetProject()
        if (page.value === 'detail') {
          id.value = ''
          page.value = 'list'
        }
      }
      canWrite.value = !!data.canWrite
      picker.catalog.value = data.catalog
      tools.caps.value = {
        images: !!data.images,
        canWrite: data.canWrite,
        allowWrite: data.allowWrite,
        allowFull: data.allowFull,
        fileDownloads: data.fileDownloads,
        textFiles: data.textFiles,
        changes: data.changes,
        respond: data.respond,
        approve: !!data.approve,
        services: data.services,
        logs: data.logs,
        usage: !!data.usage,
        pushKey: data.pushKey,
        subscribed: data.subscribed,
      }
      if (res.headers?.get?.('X-Orvix-Hub') === '1' && 'PushManager' in window && 'serviceWorker' in navigator) {
        const currentCaps = tools.caps.value
        void fetch('/connect/notifications', { cache: 'no-store', signal: AbortSignal.timeout(8000) }).then(async response => {
          if (!response.ok) return
          const info = await response.json()
          if (tools.caps.value !== currentCaps || !paired.value) return
          pushCSRF = info.csrf
          tools.caps.value.pushKey = info.key
          tools.caps.value.subscribed = !!info.subscribed
        }).catch(() => {})
      }
      switchingProject.value = false
      if (page.value === 'new' && !canWrite.value) page.value = 'list'
      if (page.value === 'usage' && !tools.caps.value.usage) page.value = 'list'
      if (waiting.value) notice.value = ''
      else if (fellBack && opts?.explicitProject) notice.value = '所选项目已取消授权，已切换到默认项目'
      if (tools.pending.value) void tools.checkResult()
      waiting.value = ''
      if (!paired.value) page.value = 'list'
      paired.value = true
      stream()
      route.start(csrf, res.headers?.get?.('X-Orvix-Hub') === '1', res.headers?.get?.('X-Orvix-STUN') === '1', Math.max(1,Math.round(performance.now() - began)))
      if (page.value === 'usage' && tools.caps.value.usage) void usageCtl.reload()
    } catch {
      if (seq !== epoch) return
      switchingProject.value = false
      online.value = false
      notice.value = '主机暂时离线，正在重试'
      reconnect(5000)
    } finally {
      clearTimeout(timeoutId)
      if (bootAbort === controller) bootAbort = undefined
    }
  }

  async function pair() {
    scannedInvite = false
    if (demo) {
      paired.value = online.value = true
      rows.value = examples()
      projects.value = [{ id: 'Orvix', name: 'Orvix' }, { id: 'Storefront', name: 'Storefront' }]
      projectId.value = 'Orvix'
      go('list')
      return
    }
    if (!invite.value.trim() || waiting.value) return
    if (homePIN.value && !/^\d{8}$/.test(invite.value)) return
    close()
    resetStreamBaseline()
    projectId.value = ''
    loadedProjectId = ''
    writeSavedProject(demo, '')
    const seq = epoch
    waiting.value = '…'
    try {
      let token = invite.value.trim()
      if (token.startsWith('https://')) {
        const link = new URL(token)
        if (link.origin !== location.origin) throw Error()
        token = new URLSearchParams(link.hash.slice(1)).get('invite') || ''
      }
      const res = await post('pair', { invite: token })
      if (seq !== epoch) return
      if (!res.ok) {
        waiting.value = ''
        if (res.status === 409) { await refresh(true); return }
        notice.value = res.status === 429 ? '尝试次数过多，请稍后再试' :
          res.status === 401 ? '邀请已使用或过期，请从电脑获取新的配对码' : '配对失败，请重新获取邀请'
        if (res.status === 401 || homePIN.value) invite.value = ''
        return
      }
      const data = await res.json()
      if (seq !== epoch) return
      invite.value = ''
      waiting.value = data.paired ? '…' : data.code
      expires = data.paired ? 0 : Date.now() + 120000
      await refresh(true)
    } catch {
      if (seq === epoch) {
        waiting.value = ''
        if (homePIN.value) invite.value = ''
        notice.value = '配对失败，请检查网络并获取新邀请'
      }
    }
  }

  async function logout() {
    if (!demo) {
      try {
        const res = await post('logout', {})
        if (!res.ok && res.status !== 401) throw Error()
      } catch {
        notice.value = '注销失败，请重试或在电脑上撤销授权'
        return
      }
    }
    reset()
  }

  if (!demo) {
    if ('serviceWorker' in navigator) {
      void navigator.serviceWorker.register('/mobile-sw.js').catch(() => { tools.caps.value.pushKey = '' })
    }
    if (!standalone) invite.value = new URLSearchParams(location.hash.slice(1)).get('invite') || ''
    scannedInvite = !!invite.value
    if (location.hash) history.replaceState(null, '', location.pathname)
    const hide = () => {
      route.stop()
      close()
      online.value = false
    }
    const show = () => { if (!document.hidden) void refresh(false); else hide() }
    let networkTimer = 0
    const network = (navigator as Navigator & { connection?: EventTarget & { type?: string } }).connection
    let networkType = network?.type
    const changed = () => {
      clearTimeout(networkTimer)
      if (document.hidden) return
      hide()
      if (navigator.onLine !== false) networkTimer = window.setTimeout(() => { if (!document.hidden) void refresh(false) }, lan.value ? 0 : 400)
    }
    const typeChanged = () => {
      if (networkType === network?.type) return
      networkType = network?.type
      changed()
    }
    network?.addEventListener('change', typeChanged)
    window.addEventListener('online', changed)
    window.addEventListener('offline', changed)
    document.addEventListener('visibilitychange', show)
    window.addEventListener('pagehide', hide)
    window.addEventListener('pageshow', show)
    onUnmounted(() => {
      route.stop()
      close()
      clearTimeout(networkTimer)
      network?.removeEventListener('change', typeChanged)
      window.removeEventListener('online', changed)
      window.removeEventListener('offline', changed)
      document.removeEventListener('visibilitychange', show)
      window.removeEventListener('pagehide', hide)
      window.removeEventListener('pageshow', show)
    })
    if (document.readyState === 'complete') show()
  }

  // iOS 键盘会改变可见视口的位置和高度，保持输入区在其上方。
  const viewport = window.visualViewport
  if (viewport) {
    const align = () => {
      if (viewport.scale !== 1) return
      document.documentElement.style.setProperty('--screen-height', viewport.height + 'px')
      document.documentElement.style.setProperty('--screen-top', viewport.offsetTop + 'px')
    }
    align()
    viewport.addEventListener('resize', align)
    viewport.addEventListener('scroll', align)
    onUnmounted(() => {
      viewport.removeEventListener('resize', align)
      viewport.removeEventListener('scroll', align)
    })
  }
  return {
    ...tools,
    stepLabels, conversation,
    ...attachment,
    readyToSend,
    supportsPhotos,
    pick,
    usage,
    openUsage,
    controllable, canStop, stopDisabled,
    maySend,
    mayAnswer,
    mayApprove,
    page,
    hubPath, routeLabel: route.label, latency: route.latency,
    host,
    online,
    demo,
    canWrite,
    paired,
    notice,
    query,
    filter,
    draft, iosEditor, draftKey, hasDraft,
    project,
    projectId,
    isChat, hasStandalone, newChat,
    activeProjectChip,
    currentProjectLabel,
    projectMenuOpen,
    chooseProject,
    switchingProject,
    detailPending,
    switchProject,
    invite,
    waiting,
    pinPairing,
    homePIN,
    needsPairing,
    projects,
    sessions,
    active,
    go,
    openSession,
    send,
    stop,
    pair,
    logout,
    refresh,
    displayTime,
    tone,
    diffTone,
    tabs,
    searching,
    searchInput,
    replyInput,
    growDraft,
    feed,
    pullY,
    pullStart,
    pullMove,
    pullEnd,
    pullCancel,
    edgeStart,
    edgeEnd,
    sheetStart,
    sheetEnd,
    showScrollDown,
    onMessagesScroll,
    bottom,
    finding, findInput, findQuery, hits, hitIndex, currentHit, toggleFind, moveHit, reuseMessage,
    selectedMsg,
    tapMessage,
    copyText,
    toggleSearch,
    setFilter,
  }
}

createApp({ setup, render }).component('PlainDraft', PlainDraft).component('MobileReply', MobileReply).mount('#app')
