import { computed, getCurrentScope, nextTick, onScopeDispose, ref, watch, type Ref } from 'vue'
import { errorMessage, type createApi } from './api'
import { confirmAction } from './confirm'
import { useProjectEnv } from './projectEnv'
import type { PanelState } from './panel'
import type {
  DesktopSnapshot, ProjectDetail, ProjectSettingsPayload, ProjectTaskEdit,
  RuntimeCatalog, RuntimeInstall, RuntimePlan,
} from './types'

type ProjectHost = {
  taskMap: Ref<DesktopSnapshot['Tasks']>
  servicesOpen: Ref<boolean>
  serviceError: Ref<string>
  desktop: (op?: string, project?: string) => unknown
  inspectProject: (id: string) => void
  resetServiceFilters: () => void
}

export function useProjectSettings(
  { isBrowser, mockHost, openers }: PanelState,
  api: ReturnType<typeof createApi>,
  { taskMap, servicesOpen, serviceError, desktop, inspectProject, resetServiceFilters }: ProjectHost,
) {
  const { apiRequest, showToast } = api
  const settingsOpen = ref(false)
  const settingsLoading = ref(false)
  const settingsSaving = ref(false)
  const settingsTab = ref<'basic' | 'tasks' | 'env'>('basic')
  const settingsError = ref('')
  const settingsServerHasRunning = ref(false)
  const settingsServerRunningIDs = ref<string[]>([])
  const settingsIsNew = ref(false)
  const settingsDeleteConfirm = ref(false)
  const settingsStopBeforeDelete = ref(false)
  const settingsDraft = ref<ProjectDetail | null>(null)
  const emptyCatalog = (): RuntimeCatalog => ({
    java: [],
    node: [],
    systemJava: { home: '', version: '' },
    systemNode: { home: '', version: '' },
  })
  const emptyPlan = (): RuntimePlan => ({
    javaProject: false,
    nodeProject: false,
    java: { home: '', version: '' },
    javaSource: '',
    javaSpec: '',
    node: { home: '', version: '' },
    nodeSource: '',
    nodeSpec: '',
  })
  const settingsRuntimes = ref(emptyCatalog())
  const settingsPlan = ref(emptyPlan())
  const editingTaskIdx = ref(-1)
  const projectEnv = useProjectEnv(settingsDraft, api)
  let originalProject = ''
  const detectingTasks = ref(false)
  let runtimeRequest: AbortController | undefined
  function cancelRuntimeRequest() {
    runtimeRequest?.abort()
    runtimeRequest = undefined
  }
  watch(settingsDraft, () => {
    cancelRuntimeRequest()
    detectingTasks.value = false
  }, {flush:'sync'})
  if (getCurrentScope()) onScopeDispose(cancelRuntimeRequest)

  // 实时跟踪当前设置中正在运行的任务编号，任务停止后立即解除单行编辑限制。
  const settingsRunningTaskIDs = computed<Set<string>>(() => {
    const id = settingsDraft.value?.id
    if (!id) return new Set<string>()
    const liveList = taskMap.value[id]
    if (liveList) return new Set(liveList.filter(t => t.Info.pid > 0).map(t => t.ID))
    return new Set(settingsServerRunningIDs.value)
  })
  const settingsHasRunning = computed(() => {
    const id = settingsDraft.value?.id
    if (!id) return false
    if (taskMap.value[id]) return settingsRunningTaskIDs.value.size > 0
    return settingsRunningTaskIDs.value.size > 0 || settingsServerHasRunning.value
  })
  // 判断设置面板中某条任务是否正在运行，仅限制运行中任务的敏感字段。
  function isSettingsTaskRunning(taskId: string): boolean {
    return !!taskId && settingsRunningTaskIDs.value.has(taskId)
  }

  // 检测任务依赖图中是否存在环依赖，保存前即时提示冲突链路。
  const settingsDepCycle = computed(() => {
    const tasks = settingsDraft.value?.tasks || []
    if (!tasks.length) return ''
    const byID = new Map(tasks.map(t => [t.id, t]))
    const color = new Map<string, 0 | 1 | 2>()
    const stack: string[] = []
    function dfs(id: string): string[] | null {
      color.set(id, 1)
      stack.push(id)
      const task = byID.get(id)
      for (const dep of task?.dependsOn || []) {
        if (!byID.has(dep)) continue
        const state = color.get(dep) || 0
        if (state === 1) {
          const start = stack.indexOf(dep)
          return [...stack.slice(start), dep]
        }
        if (state === 0) {
          const hit = dfs(dep)
          if (hit) return hit
        }
      }
      stack.pop()
      color.set(id, 2)
      return null
    }
    for (const t of tasks) {
      if ((color.get(t.id) || 0) === 0) {
        const cycle = dfs(t.id)
        if (cycle) {
          const names = cycle.map(id => byID.get(id)?.name.trim() || id)
          return '依赖存在循环：' + names.join(' → ')
        }
      }
    }
    return ''
  })

  // 给尚未保存的任务分配稳定编号，保留工作目录、环境变量与就绪超时配置。
  function editableTask(t: ProjectTaskEdit): ProjectTaskEdit {
    return {
      ...t,
      id: t.id || globalThis.crypto?.randomUUID?.() || Date.now().toString(36) + Math.random().toString(36).slice(2),
      dir: t.dir || '',
      env: t.env || '',
      dependsOn: [...(t.dependsOn || [])],
      healthURL: t.healthURL || '',
      readyTimeoutSec: t.readyTimeoutSec && t.readyTimeoutSec > 0 ? t.readyTimeoutSec : 30,
      autoRestart: !!t.autoRestart,
      maxRestarts: Math.max(1, Math.min(10, t.maxRestarts || 3)),
    }
  }
  // 复制项目字段和任务依赖，取消编辑不污染原始快照。
  function openDraftInSettings(detail: ProjectDetail, payload?: Partial<ProjectSettingsPayload>, isNew = false) {
    settingsDraft.value = {
      ...detail, group:detail.group || '', fixedContext:detail.fixedContext || '',
      runtime: { java: detail.runtime?.java || '', node: detail.runtime?.node || '', manager: detail.runtime?.manager || '' },
      tasks: (detail.tasks || []).map(editableTask),
    }
    settingsServerHasRunning.value = !!payload?.hasRunning
    const rawRunning = payload?.runningTasks as Record<string, boolean> | string[] | undefined
    settingsServerRunningIDs.value = Array.isArray(rawRunning)
      ? rawRunning.slice()
      : rawRunning && typeof rawRunning === 'object'
        ? Object.keys(rawRunning).filter(k => !!rawRunning[k])
        : []
    if (payload?.openers) openers.value = payload.openers
    settingsRuntimes.value = payload?.runtimes ?? emptyCatalog()
    settingsPlan.value = payload?.plan ?? emptyPlan()
    originalProject = JSON.stringify(settingsDraft.value)
    settingsIsNew.value = isNew
    settingsError.value = ''
    settingsDeleteConfirm.value = false
    settingsStopBeforeDelete.value = false
    editingTaskIdx.value = -1
    settingsTab.value = isNew ? 'tasks' : 'basic'
    settingsOpen.value = true
  }

  const addingProjects = ref(false)
  // 同一时间只打开一个文件夹选择框，在总览导入后直接展示新增项目与跳过原因。
  async function addProjects() {
    if (addingProjects.value) return
    if (!isBrowser || mockHost) {
      desktop('add')
      return
    }
    addingProjects.value = true
    serviceError.value = ''
    try {
      const picked = await apiRequest<{ dirs: string[] }>('/api/dialog/folders', 'POST', {
        title: '选择项目文件夹（支持粘贴路径与 Ctrl 多选）',
        multi: true,
      })
      if (!picked.dirs?.length) return
      const res = await apiRequest<{
        added?: { id: string; name: string }[]
        skipped?: number
        skippedDirs?: { dir: string; name?: string; reason: string }[]
        needSetup?: boolean
        draft?: ProjectSettingsPayload
        message?: string
      }>('/api/projects/import', 'POST', { dirs: picked.dirs })
      if (res.needSetup && res.draft) {
        openDraftInSettings(res.draft.project, res.draft, true)
        showToast('未自动识别到启动命令，请补充项目配置后保存')
        return
      }
      if (res.message) showToast(res.message)
      else if (res.skippedDirs?.length) {
        showToast(`跳过 ${res.skippedDirs.length} 个目录：` + res.skippedDirs.slice(0, 2).map(s => `${s.name || s.dir}（${s.reason}）`).join('、'))
      }
      if (res.added?.length) {
        const firstId = res.added[0].id
        if (servicesOpen.value) {
          resetServiceFilters()
          desktop()
        } else nextTick(() => inspectProject(firstId))
      }
    } catch (e) {
      serviceError.value = errorMessage(e)
    } finally {
      addingProjects.value = false
    }
  }

  // 从命令入口直接定位对应设置项，避免重复查找。
  async function openProjectSettings(projectId: string, tab: 'basic' | 'tasks' | 'env' = 'basic', taskID = '') {
    if (!projectId || settingsLoading.value) return
    if (!isBrowser || mockHost) {
      desktop('settings', projectId)
      return
    }
    settingsLoading.value = true
    settingsError.value = ''
    try {
      const payload = await apiRequest<ProjectSettingsPayload>(`/api/projects/${encodeURIComponent(projectId)}`)
      openDraftInSettings(payload.project, payload, false)
      settingsTab.value = tab
      if (taskID) editingTaskIdx.value = payload.project.tasks.findIndex(t => t.id === taskID)
    } catch (e) {
      serviceError.value = errorMessage(e)
    } finally {
      settingsLoading.value = false
    }
  }

  function closeProjectSettings() {
    settingsOpen.value = false
    originalProject = ''
    settingsDraft.value = null
    settingsError.value = ''
    settingsDeleteConfirm.value = false
    editingTaskIdx.value = -1
  }

  async function requestCloseProjectSettings() {
    const draft = settingsDraft.value
    if (!draft || settingsSaving.value) return
    if (originalProject !== JSON.stringify(draft) &&
        !await confirmAction('放弃修改', '项目设置尚未保存，确定放弃本次修改？', true)) return
    if (settingsDraft.value === draft && !settingsSaving.value) closeProjectSettings()
  }

  async function refreshSettingsRuntime() {
    cancelRuntimeRequest()
    const d = settingsDraft.value
    if (!d || !d.dir.trim() || !isBrowser || mockHost) return
    const controller = new AbortController()
    runtimeRequest = controller
    const dir = d.dir.trim()
    try {
      const res = await apiRequest<{ runtimes: RuntimeCatalog; plan: RuntimePlan }>('/api/projects/inspect-runtime', 'POST', {
        dir,
        runtime: d.runtime,
      }, controller.signal)
      if (controller.signal.aborted || dir !== d.dir.trim()) return
      settingsRuntimes.value = res.runtimes
      settingsPlan.value = res.plan
    } catch (e) {
      if (!controller.signal.aborted && dir === d.dir.trim()) settingsError.value = errorMessage(e)
    } finally {
      if (runtimeRequest === controller) runtimeRequest = undefined
    }
  }

  async function browseProjectDir() {
    const d = settingsDraft.value
    if (!d || !isBrowser || mockHost) return
    try {
      const res = await apiRequest<{ dirs: string[] }>('/api/dialog/folders', 'POST', {
        title: '选择项目根目录',
        multi: false,
      })
      if (settingsDraft.value === d && res.dirs?.[0]) {
        d.dir = res.dirs[0]
        if (!d.name.trim()) {
          const parts = d.dir.replace(/[\\/]+$/, '').split(/[\\/]/)
          d.name = parts.at(-1) || ''
        }
        await refreshSettingsRuntime()
      }
    } catch (e) {
      if (settingsDraft.value === d) settingsError.value = errorMessage(e)
    }
  }

  async function browseRuntimeDir(kind: 'java' | 'node') {
    const d = settingsDraft.value
    if (!d || !isBrowser || mockHost) return
    try {
      const res = await apiRequest<{ dirs: string[] }>('/api/dialog/folders', 'POST', {
        title: kind === 'java' ? '选择 JDK 安装目录' : '选择 Node 安装目录',
        multi: false,
      })
      if (settingsDraft.value !== d || !res.dirs?.[0]) return
      const valid = await apiRequest<RuntimeInstall>('/api/runtimes/validate', 'POST', {
        dir: res.dirs[0],
        kind,
      })
      if (settingsDraft.value !== d) return
      d.runtime[kind] = valid.home
      settingsError.value = ''
      await refreshSettingsRuntime()
    } catch (e) {
      if (settingsDraft.value === d) settingsError.value = errorMessage(e)
    }
  }

  // 补充识别的任务并初始化依赖选项。
  async function redetectProjectTasks() {
    const d = settingsDraft.value
    if (!d || !d.dir.trim() || !isBrowser || mockHost || detectingTasks.value || settingsSaving.value) return
    const dir = d.dir.trim(), manager = d.runtime.manager || ''
    detectingTasks.value = true
    try {
      const detected = await apiRequest<ProjectDetail>('/api/projects/detect', 'POST', {dir, manager})
      if (settingsDraft.value !== d || dir !== d.dir.trim() || manager !== (d.runtime.manager || '')) return
      const existingCmds = new Set(d.tasks.map(t => t.command.trim()))
      let added = 0
      for (const t of detected.tasks || []) {
        if (!existingCmds.has(t.command.trim())) {
          existingCmds.add(t.command.trim())
          d.tasks.push(editableTask(t))
          added++
        }
      }
      if (detected.scripts) d.scripts = detected.scripts
      showToast(added > 0 ? `已补充识别 ${added} 条命令` : '未发现新的可识别命令')
    } catch (e) {
      if (settingsDraft.value === d) settingsError.value = errorMessage(e)
    } finally {
      if (settingsDraft.value === d) detectingTasks.value = false
    }
  }

  // 新建可作为依赖的任务。
  function addSettingsTask() {
    const d = settingsDraft.value
    if (!d) return
    d.tasks.push(editableTask({ id: '', name: '', command: '', service: true, followTree: false, favorite: true }))
    editingTaskIdx.value = d.tasks.length - 1
  }

  // 复制现有任务生成新 ID 副本，便于基于同目录配置派生多套环境命令。
  function duplicateSettingsTask(idx: number) {
    const d = settingsDraft.value
    const src = d?.tasks[idx]
    if (!d || !src) return
    const copy = editableTask({
      ...src,
      id: '',
      name: (src.name.trim() || '任务') + ' (副本)',
      dependsOn: [...(src.dependsOn || [])],
    })
    d.tasks.splice(idx + 1, 0, copy)
    editingTaskIdx.value = idx + 1
  }

  // 调整任务启动顺序，并同步更新当前展开编辑项索引。
  function moveSettingsTask(idx: number, delta: -1 | 1) {
    const d = settingsDraft.value
    if (!d) return
    const target = idx + delta
    if (idx < 0 || idx >= d.tasks.length || target < 0 || target >= d.tasks.length) return
    const [moved] = d.tasks.splice(idx, 1)
    d.tasks.splice(target, 0, moved)
    if (editingTaskIdx.value === idx) editingTaskIdx.value = target
    else if (editingTaskIdx.value === target) editingTaskIdx.value = idx
  }

  // 删除任务并移除悬空依赖。
  function removeSettingsTask(idx: number) {
    const d = settingsDraft.value
    if (!d) return
    const [removed] = d.tasks.splice(idx, 1)
    if (removed) for (const t of d.tasks) t.dependsOn = t.dependsOn?.filter(id => id !== removed.id)
    if (editingTaskIdx.value === idx) editingTaskIdx.value = -1
    else if (editingTaskIdx.value > idx) editingTaskIdx.value--
  }

  function showFieldError(message: string, field: string, task = -1) {
    settingsError.value = message
    settingsTab.value = task < 0 ? 'basic' : 'tasks'
    editingTaskIdx.value = task
    const draft = settingsDraft.value
    nextTick(() => {
      if (typeof document === 'undefined' || draft !== settingsDraft.value) return
      const input = document.querySelector?.<HTMLElement>('.settingsModal [data-project-field="' + field + '"]')
      input?.scrollIntoView({block:'center'})
      input?.focus({preventScroll:true})
    })
  }

  // 只规范化提交副本。校验未通过或请求失败时，保留用户输入。
  async function saveProjectSettings() {
    const d = settingsDraft.value
    if (!d || settingsSaving.value || detectingTasks.value) return
    if (!d.name.trim() || !d.dir.trim()) {
      return showFieldError('请填写项目名称和绝对路径', !d.name.trim() ? 'name' : 'dir')
    }
    if (settingsDepCycle.value) {
      settingsError.value = settingsDepCycle.value
      settingsTab.value = 'tasks'
      return
    }
    const tasks = []
    for (const [index, task] of d.tasks.entries()) {
      if (!task.name.trim() || !task.command.trim()) {
        return showFieldError('每条命令都必须填写名称和执行命令', !task.name.trim() ? 'taskName' : 'command', index)
      }
      const readyTimeoutSec = Number(task.readyTimeoutSec ?? 0)
      if (!Number.isInteger(readyTimeoutSec) || (readyTimeoutSec !== 0 && (readyTimeoutSec < 3 || readyTimeoutSec > 300))) {
        return showFieldError('就绪超时时间须为 3–300 秒的整数', 'readyTimeoutSec', index)
      }
      const raw = task.maxRestarts
      let maxRestarts = raw == null || String(raw) === '' ? 3 : Number(raw)
      if (!Number.isInteger(maxRestarts) || maxRestarts < 1 || maxRestarts > 10) {
        if (task.autoRestart) return showFieldError('最大重启次数须为 1–10 的整数', 'maxRestarts', index)
        maxRestarts = 3
      }
      tasks.push({ ...task, readyTimeoutSec, maxRestarts })
    }
    if (projectEnv.envMode.value === 'table') projectEnv.syncEnvToText()
    settingsSaving.value = true
    settingsError.value = ''
    try {
      await apiRequest('/api/projects/save', 'POST', { project: { ...d, tasks } })
      if (settingsDraft.value !== d) return
      if (settingsIsNew.value && servicesOpen.value) resetServiceFilters()
      closeProjectSettings()
      desktop()
    } catch (e) {
      if (settingsDraft.value === d) settingsError.value = errorMessage(e)
    } finally {
      settingsSaving.value = false
    }
  }

  async function deleteCurrentProject() {
    const d = settingsDraft.value
    if (!d || !d.id || settingsSaving.value) return
    settingsSaving.value = true
    settingsError.value = ''
    try {
      await apiRequest(`/api/projects/${encodeURIComponent(d.id)}/delete`, 'POST', {
        stopFirst: settingsStopBeforeDelete.value,
      })
      if (settingsDraft.value !== d) return
      const name = d.name
      closeProjectSettings()
      showToast(`已移除项目：${name}（源文件已保留）`)
      desktop()
    } catch (e) {
      if (settingsDraft.value === d) settingsError.value = errorMessage(e)
    } finally {
      settingsSaving.value = false
    }
  }

  return {
    addingProjects, openDraftInSettings,
    settingsOpen, settingsLoading, settingsSaving,
    settingsTab, settingsError, settingsHasRunning, settingsRunningTaskIDs, isSettingsTaskRunning, settingsDepCycle,
    settingsIsNew, settingsDeleteConfirm, settingsStopBeforeDelete,
    settingsDraft, settingsRuntimes, settingsPlan, editingTaskIdx, ...projectEnv,
    addProjects, openProjectSettings,
    closeProjectSettings, requestCloseProjectSettings, refreshSettingsRuntime, browseProjectDir, browseRuntimeDir, detectingTasks, redetectProjectTasks, addSettingsTask, duplicateSettingsTask,
    moveSettingsTask, removeSettingsTask, saveProjectSettings, deleteCurrentProject,
  }
}
