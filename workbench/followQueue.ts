import { errorMessage } from './api'
import { computed, nextTick, reactive } from 'vue'
import type { PanelState } from './panel'
import type { Draft, FollowItem } from './types'

function occupied(d: Draft) {
  return !!(d.text || d.images.length || d.files.length)
}

// 移回时沿用只读权限。若取消排队失败，只撤销未被继续编辑的临时副本。
function restoreToDraft(d: Draft, item: FollowItem, images: string[]) {
  const previous = {
    text: d.text, files: d.files, images: d.images, plan: d.plan,
    selectedCollaborators: d.selectedCollaborators, dismissedCollaborators: d.dismissedCollaborators,
    write: d.write, readOnly: d.readOnly, review: d.review, fullFor: d.fullFor, fast: d.fast,
  }
  const collaborators = [item.Helper, item.Second].filter((name): name is string =>
    !!name && !(item.PeerProfile && name === 'Codex'))
  Object.assign(d, {
    text: item.Prompt.replace(/^\//,'//'), images, files: [...(item.AttachedFiles ?? []), ...(item.UploadedFiles ?? [])],
    selectedCollaborators: collaborators, dismissedCollaborators: undefined,
    write: false, readOnly: true, review: false, fullFor: undefined, fast: false, plan: item.Plan,
  })
  const keys = Object.keys(previous) as (keyof typeof previous)[]
  const staged = keys.map(key => {
    const value = d[key]
    return Array.isArray(value) ? [...value] : value
  })
  return () => {
    const unchanged = keys.every((key, index) => {
      const value = d[key], original = staged[index]
      if (!Array.isArray(value) || !Array.isArray(original)) return value === original
      return value.length === original.length && value.every((entry, i) => entry === original[i])
    })
    if (unchanged) Object.assign(d, previous)
  }
}

export function useFollowQueue(
  { saved, drafts, draft, current, editor, notice }: PanelState,
  readImages: (ids: string[], error: string) => Promise<string[]>,
) {
  const follow = computed(() => {
    const result: Record<number, FollowItem[]> = {}
    for (const s of saved.value) if (s.Follows?.length) result[s.ID] = s.Follows
    return result
  })
  const pending = reactive(new Set<string>())
  const followBusy = (id: number, item: number) =>
    pending.has('cancel:' + id + ':' + item) || pending.has('resume:' + id + ':' + item)

  async function removeFollow(id: number, edit = false, followID = follow.value[id]?.[0]?.ID) {
    const item = follow.value[id]?.find(f => f.ID === followID)
    const d = drafts.value[id]
    const key = 'cancel:' + id + ':' + followID
    if (!item || pending.has(key) || (edit && (!d || occupied(d) || d.loading))) return
    pending.add(key)
    let rollback: (() => void) | undefined
    try {
      if (edit) {
        d.loading = true
        const images = item.ImageIDs?.length ? await readImages(item.ImageIDs, '读取排队图片失败，消息已保留') : []
        if (draft.value !== d || occupied(d) || !follow.value[id]?.some(f => f.ID === item.ID)) return
        rollback = restoreToDraft(d, item, images)
        nextTick(() => { if (current.value === id) editor.value?.focus() })
      }
      await window.workbenchCommand({ Action: 'cancelFollow', ID: id, FollowID: item.ID })
    } catch (err) {
      rollback?.()
      notice.value = errorMessage(err)
    } finally {
      if (edit) d.loading = false
      pending.delete(key)
    }
  }

  async function resumeFollow(id: number) {
    const item = follow.value[id]?.[0]
    if (!item?.Paused || followBusy(id, item.ID)) return
    const key = 'resume:' + id + ':' + item.ID
    pending.add(key)
    try {
      await window.workbenchCommand({ Action: 'resumeFollow', ID: id, FollowID: item.ID })
    } catch (err) {
      notice.value = errorMessage(err)
    } finally {
      pending.delete(key)
    }
  }

  return { follow, followBusy, removeFollow, resumeFollow }
}
