import { computed, getCurrentScope, nextTick, onScopeDispose, ref, watch, type Ref } from 'vue'
import { errorMessage, parseEnvRows, sensitiveEnvKey, serializeEnvRows, type createApi } from './api'
import type { EnvRow, ProjectDetail, ProjectEnvFile } from './types'

type Entry = { key: string; value: string; secret?: boolean }
type Preview = { file?: string; files?: ProjectEnvFile[]; entries?: Entry[] }
const keyOf = (key: string) => key.trim().toUpperCase()

export function useProjectEnv(settingsDraft: Ref<ProjectDetail | null>, {apiRequest, showToast}: ReturnType<typeof createApi>) {
  const envMode = ref<'table' | 'raw'>('table')
  const envRows = ref<EnvRow[]>([])
  const envImportOpen = ref(false)
  const envImportTrigger = ref<HTMLButtonElement>()
  const envImportLoading = ref(false)
  const envImportError = ref('')
  const envImportFiles = ref<ProjectEnvFile[]>([])
  const envImportSelectedFile = ref('')
  const envImportRows = ref<{ key: string; value: string; secret: boolean; selected: boolean; exists: boolean }[]>([])

  let request: AbortController | undefined
  const envSelectedCount = computed(() => envImportRows.value.filter(r => r.selected).length)
  const maskedKeys = new Set<string>()
  let initialDir = ''
  const currentKeys = computed(() => {
    const rows = envMode.value === 'raw' ? parseEnvRows(settingsDraft.value?.env || '') : envRows.value
    return new Map(rows.map(row => [keyOf(row.key), row.secret]))
  })
  // 预览打开后仍可编辑表格，新产生的覆盖必须由用户重新勾选。
  watch(() => envImportRows.value.length ? currentKeys.value : undefined, keys => {
    if (!keys) return
    for (const row of envImportRows.value) {
      const id = keyOf(row.key)
      if (!row.exists && keys.has(id)) row.selected = false
      row.exists = keys.has(id)
      row.secret ||= !!keys.get(id)
    }
  })

  function closeEnvImport() {
    request?.abort()
    request = undefined
    envImportLoading.value = false
    envImportOpen.value = false
    envImportSelectedFile.value = ''
    envImportError.value = ''
    envImportFiles.value = []
    envImportRows.value = []
  }

  function dismissEnvImport() {
    closeEnvImport()
    nextTick(() => envImportTrigger.value?.focus({preventScroll:true}))
  }

  // 换项目时释放预览和值，改目录时只撤销预览，保留编辑中的变量。
  watch(settingsDraft, draft => {
    closeEnvImport()
    initialDir = draft?.dir?.trim() || ''
    maskedKeys.clear()
    envMode.value = 'table'
    syncEnvFromText()
  }, { flush: 'sync' })
  watch(() => settingsDraft.value?.dir, closeEnvImport, { flush: 'sync' })
  if (getCurrentScope()) onScopeDispose(closeEnvImport)

  function syncEnvFromText() {
    const rows = parseEnvRows(settingsDraft.value?.env || '')
    for (const row of rows) row.secret ||= maskedKeys.has(keyOf(row.key))
    envRows.value = rows
  }

  function updateEnvKey(row: EnvRow) {
    if (!row.secret && sensitiveEnvKey(row.key)) {
      row.secret = true
      row.revealed = false
    }
    syncEnvToText()
  }

  function syncEnvToText() {
    if (settingsDraft.value) {
      settingsDraft.value.env = serializeEnvRows(envRows.value)
    }
  }

  function switchEnvMode(mode: 'table' | 'raw') {
    if (envMode.value === mode) return
    if (mode === 'raw') syncEnvToText()
    else syncEnvFromText()
    envMode.value = mode
  }

  function addEnvRow() {
    envRows.value.push({ key: '', value: '', secret: false, revealed: true })
  }

  function removeEnvRow(idx: number) {
    envRows.value.splice(idx, 1)
    syncEnvToText()
  }

  function selectEnvImportFile(name: string, fallback?: Entry[]) {
    envImportSelectedFile.value = name
    const file = envImportFiles.value.find(f => f.name === name)
    const entries = file?.entries?.length ? file.entries : fallback?.length ? fallback : parseEnvRows(file?.content || '')
    const existing = currentKeys.value
    envImportRows.value = entries.map(({ key, value, secret }) => {
      const id = keyOf(key)
      return {
        key, value, selected: true, exists: existing.has(id),
        secret: !!secret || sensitiveEnvKey(key) || !!existing.get(id) || maskedKeys.has(id),
      }
    })
  }

  function selectEnvImportRows(mode: 'all' | 'new' | 'none') {
    for (const row of envImportRows.value) row.selected = mode === 'all' || (mode === 'new' && !row.exists)
  }

  async function loadProjectEnvFile(file = '') {
    const d = settingsDraft.value
    if (!d?.dir.trim() || envImportLoading.value) return
    closeEnvImport()
    const controller = new AbortController()
    request = controller
    envImportOpen.value = true
    envImportLoading.value = true
    const scope = d.id && initialDir === d.dir.trim()
      ? 'project=' + encodeURIComponent(d.id)
      : 'dir=' + encodeURIComponent(d.dir.trim())
    const url = '/api/projects/env-file?' + scope + (file ? '&file=' + encodeURIComponent(file) : '')
    try {
      const res = await apiRequest<Preview>(url, 'GET', undefined, controller.signal)
      if (request !== controller) return
      envImportFiles.value = res.files || []
      if (!envImportFiles.value.length && !res.entries?.length) {
        envImportError.value = '项目根目录未发现可读取的 .env 文件'
        return
      }
      selectEnvImportFile(file || res.file || envImportFiles.value[0]?.name || '', res.entries)
    } catch (err) {
      if (request === controller) envImportError.value = errorMessage(err)
    } finally {
      if (request === controller) {
        request = undefined
        envImportLoading.value = false
      }
    }
  }

  function applyEnvImport() {
    if (!settingsDraft.value || !envImportOpen.value || envImportLoading.value || envImportError.value) return
    const picked = envImportRows.value.filter(row => row.selected && row.key.trim())
    if (!picked.length) return showToast('请先勾选要导入的变量')
    if (envMode.value === 'raw') syncEnvFromText()
    const rows = envRows.value
    const indices = new Map(rows.map((row, i) => [keyOf(row.key), i]))
    for (const item of picked) {
      const key = item.key.trim()
      const id = keyOf(key)
      const index = indices.get(id) ?? rows.length
      const secret = item.secret || !!rows[index]?.secret
      if (secret) maskedKeys.add(id)
      rows[index] = {key, value: item.value, secret, revealed: !secret}
      indices.set(id, index)
    }
    syncEnvToText()
    dismissEnvImport()
    showToast('已导入 ' + picked.length + ' 项环境变量，点击保存后生效')
  }

  return {
    envMode, envRows, envImportOpen, envImportLoading, envImportError, envImportFiles,
    envImportSelectedFile, envImportRows, envSelectedCount, selectEnvImportRows, envImportTrigger, dismissEnvImport,
    loadProjectEnvFile, selectEnvImportFile, applyEnvImport, updateEnvKey,
    syncEnvToText, switchEnvMode, addEnvRow, removeEnvRow,
  }
}
