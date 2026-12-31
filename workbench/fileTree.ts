import {computed, ref, watch, type Ref} from 'vue'
import {errorMessage, type createApi} from './api'
import {fileIconTone} from './format'
import type {ProjectFileEntry} from './types'

export function useFileTree(
  projectID:()=>string|undefined,
  treeQuery:Readonly<Ref<string>>,
  fileDrawerOpen:Ref<boolean>,
  apiRequest:ReturnType<typeof createApi>['apiRequest'],
){
  const dirEntries = ref<Record<string,ProjectFileEntry[]>>(Object.create(null))
  const expandedDirs = ref<Record<string,boolean>>(Object.create(null))
  const fileTreeFilter = ref(''), fileTreeError = ref('')
  const loadingDirs = ref(new Set<string>())
  const fileTreeLoading = computed(() => !!loadingDirs.value.size)
  // 单层加载，缓存实例同时标识项目和刷新批次。
  async function loadFileDir(rel = '') {
    const id = projectID(), cache = dirEntries.value, loading = loadingDirs.value
    if (!id || cache[rel] || loading.has(rel)) return
    loading.add(rel)
    fileTreeError.value = ''
    try {
      const rows = await apiRequest<ProjectFileEntry[]>('/api/files/list?project='+encodeURIComponent(id)+'&path='+encodeURIComponent(rel)+treeQuery.value)
      if (cache === dirEntries.value) cache[rel] = rows || []
    } catch (e) {
      if (cache === dirEntries.value) fileTreeError.value = errorMessage(e)
    } finally { loading.delete(rel) }
  }
  // 丢弃旧目录及在途请求，仅刷新已打开的文件栏。
  function refreshFileTree() {
    dirEntries.value = Object.create(null)
    expandedDirs.value = Object.create(null)
    loadingDirs.value = new Set()
    fileTreeError.value = ''
    if (fileDrawerOpen.value) return loadFileDir()
  }
  watch(fileDrawerOpen, open => { if (open) void loadFileDir() })
  // 同步快捷键和顶栏按钮的开关状态。
  function toggleFileDrawer(open = !fileDrawerOpen.value) {
    fileDrawerOpen.value = open
    if (open) return loadFileDir()
  }
  // 仅首次展开时读取该目录。
  function toggleFileDir(rel:string) {
    expandedDirs.value[rel] = !expandedDirs.value[rel]
    if (expandedDirs.value[rel]) return loadFileDir(rel)
  }
  const visibleFileRows = computed(() => {
    const rows: (ProjectFileEntry & {depth:number, iconTone:string})[] = []
    const query = fileTreeFilter.value.trim().toLowerCase()
    // 深度优先遍历已展开节点，不触发网络请求。
    function visit(path:string,depth:number) {
      for (const row of dirEntries.value[path] || []) {
        if (row.Name.toLowerCase().includes(query)) rows.push({...row,depth,iconTone:fileIconTone(row.Name,row.IsDir)})
        if (row.IsDir && expandedDirs.value[row.Path]) visit(row.Path,depth+1)
      }
    }
    visit('',0)
    return rows
  })
  return {
    dirEntries,expandedDirs,fileTreeFilter,fileTreeLoading,fileTreeError,visibleFileRows,
    loadFileDir,refreshFileTree,toggleFileDrawer,toggleFileDir,
  }
}
