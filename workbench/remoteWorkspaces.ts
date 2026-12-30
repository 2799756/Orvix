import { computed, onMounted, onScopeDispose, ref, watch, type Ref } from 'vue'
import type { PanelState } from './panel'
import type { createApi } from './api'
import type { createServices } from './services'
import type { ContextMenuItem, Session } from './types'
import { standaloneChat } from './types'
import { confirmAction } from './confirm'

interface Chat { ID: string; Title: string; Status: string; Version: string }
interface Project { ID: string; Name: string; Chats: Chat[] | null }
interface Host { ID: string; Name: string; Worker: boolean; Online: boolean; Unavailable: boolean; Projects: Project[] | null }
interface Catalog { linked: boolean; hosts?: Host[]; self?: string }

export function remoteWorkspaces(state: PanelState, api: ReturnType<typeof createApi>, services: ReturnType<typeof createServices>, account: Ref<{linked: boolean}>) {
  const hosts = ref<Host[]>([])
  const linked = ref(false)
  const moving = ref(false)
  const loading = ref(false)
  const error = ref('')
  let epoch = 0
  const request = (action: string, data = {}) => api.apiRequest('/api/remote/workspaces', 'POST', {action, ...data})
  async function refreshHosts() {
    if (loading.value || moving.value || document.hidden) return
    const seq = ++epoch
    loading.value = true
    try {
      const data: Catalog = await request('list')
      if (seq !== epoch) return
      linked.value = !!data.linked
      hosts.value = (data.hosts || []).filter(h => h.ID !== data.self)
      error.value = ''
    } catch (e) {
      if (seq !== epoch) return
      hosts.value = []
      error.value = e instanceof Error ? e.message : '无法读取设备'
    } finally { if (seq === epoch) loading.value = false }
  }
  if (typeof document !== 'undefined' && !state.paneID) {
    let timer = 0
    onMounted(() => {
      void refreshHosts()
      document.addEventListener('visibilitychange', refreshHosts)
      timer = window.setInterval(() => { if (linked.value || error.value) void refreshHosts() }, 30000)
    })
    onScopeDispose(() => {
      ++epoch
      document.removeEventListener('visibilitychange', refreshHosts)
      window.clearInterval(timer)
    })
    watch(() => account.value.linked, connected => {
      ++epoch
      loading.value = false
      hosts.value = []
      error.value = ''
      linked.value = connected
      if (connected) void refreshHosts()
    })
  }

  const remoteHosts = computed(() => {
    const filter = state.filter.value
    const query = state.query.value.trim().toLowerCase()
    const matches = (s: Chat) => filter === '全部' || (filter === '任务' ? ['运行中','待回复'].includes(s.Status) : s.Status === filter)
    return hosts.value.map(h => ({...h, Projects: (h.Projects || []).map(p => {
      const match = [p.Name,h.Name].join(' ').toLowerCase().includes(query)
      const Chats = (p.Chats || []).filter(s => matches(s) && (match || s.Title.toLowerCase().includes(query)))
      return {...p, Chats, visible: Chats.length || (match && filter === '全部')}
    }).filter(p => p.visible)})).filter(h => h.Projects.length || (filter === '全部' && !query))
  })

  async function openRemote(h: Host, project = '', session = '') {
    try { await request('open', {target:h.ID, project, session}) }
    catch (e) { api.showToast(String(e)) }
  }
  async function move(h: Host, s: Session | Chat, push: boolean) {
    if (moving.value) return
    const dest = push ? h.Name : '本机'
    const title = '将「' + s.Title + '」移至' + dest + '？'
    const detail = '迁移对话文字和项目文件（含未提交修改），跳过 Git 历史、Git 忽略的新文件和常见密钥。请确认没有其他敏感内容。' +
      (push ? '服务器将创建独立目录。' : '本机将新建项目，并授权当前账号的设备访问。') +
      '成功后归档原对话，下一条消息由目标端 Codex 继续。'
    if (!await confirmAction(title, detail) || moving.value) return
    ++epoch
    loading.value = false
    moving.value = true
    try {
      const data = await request(push ? 'push' : 'pull', {
        target:h.ID, session:String(s.ID),
        ...('Project' in s ? {project:s.Project, sendID:s.SendID} : {version:s.Version}),
      })
      api.showToast(data.message)
      if (push && data.id) await openRemote(h, '', data.id)
    } catch (e) { api.showToast(e instanceof Error ? e.message : String(e)) }
    finally { moving.value = false; void refreshHosts() }
  }
  function moveActions(s: Session): ContextMenuItem[] {
    if (s.ID <= 0 || s.Project === standaloneChat || s.Detached || s.ParentID || s.Parallel || s.WorktreeDir || s.Follows?.length || s.ActiveSubtasks?.length || s.Status === '已归档' || state.busy(s)) return []
    return hosts.value.filter(h => h.Online && h.Worker && !h.Unavailable).map(h => ({
      label:'移至服务器 · ' + h.Name, icon: 'move', disabled:moving.value, run:() => move(h,s,true),
    }))
  }
  function remoteMenu(e: MouseEvent, h: Host, s: Chat) {
    if (!h.Worker || ['运行中','待回复'].includes(s.Status)) return
    services.showContextMenu(e.clientX,e.clientY,[{label:'移至本机', icon: 'move',disabled:moving.value,run:() => move(h,s,false)}])
  }
  return { remoteHosts, remoteMenu, openRemote, moveActions, refreshHosts, hostsError:error, hostsLoading:loading, movingChat:moving }
}
