import { ref } from 'vue'

// 跟踪原生模态确认框开启状态，便于在桌面壳中自动暂隐右侧原生 WebView2。
export const confirmOpen = ref(false)

type DialogOption = { label: string; checked: boolean }
type DialogRequest = {
  title: string
  message: string
  actionLabel: string
  cancelLabel: string
  danger?: boolean
  option?: DialogOption
  noticeKey?: string
  resolve: (accepted: boolean) => void
}

const noticeQueue: DialogRequest[] = []
let activeNoticeKey = ''

function dialogElements() {
  const dialog = window.document.getElementById('confirmDialog') as HTMLDialogElement | null
  if (!dialog) return null
  const titleEl = dialog.querySelector('#confirmTitle') as HTMLElement | null
  const msgEl = dialog.querySelector('#confirmMessage') as HTMLElement | null
  const cancelBtn = (dialog.querySelector('#confirmCancel') || dialog.querySelector('button[value="cancel"]')) as HTMLButtonElement | null
  const acceptBtn = dialog.querySelector('#confirmAccept') as HTMLButtonElement | null
  if (!titleEl || !msgEl || !acceptBtn) return null
  return { dialog, titleEl, msgEl, cancelBtn, acceptBtn }
}

function drainNoticeQueue() {
  const next = noticeQueue.shift()
  if (next) openDialog(next)
}

// 确认操作不能延迟执行，只有宿主通知可以排队。
function openDialog(item: DialogRequest) {
  const els = dialogElements()
  if (!els) {
    item.resolve(false)
    for (const pending of noticeQueue.splice(0)) pending.resolve(false)
    return
  }
  const { dialog, titleEl, msgEl, cancelBtn, acceptBtn } = els
  if (dialog.open || dialog.onclose) {
    if (!item.noticeKey) item.resolve(false)
    else noticeQueue.unshift(item)
    return
  }

  activeNoticeKey = item.noticeKey || ''
  titleEl.textContent = item.title
  msgEl.textContent = item.message
  if (cancelBtn) {
    cancelBtn.hidden = !item.cancelLabel
    cancelBtn.textContent = item.cancelLabel || '取消'
  }
  const option = item.option
  let box: HTMLInputElement | undefined
  if (option) {
    const label = document.createElement('label')
    box = document.createElement('input')
    box.type = 'checkbox'
    box.checked = option.checked
    label.append(box, document.createTextNode(option.label))
    msgEl.append(label)
  }
  acceptBtn.className = item.danger ? 'dangerBtn' : 'primaryBtn'
  acceptBtn.textContent = item.actionLabel
  dialog.returnValue = ''
  function finish(accepted: boolean) {
    dialog.onclose = null
    activeNoticeKey = ''
    confirmOpen.value = false
    if (accepted && option && box) option.checked = box.checked
    item.resolve(accepted)
    void Promise.resolve().then(drainNoticeQueue)
  }
  dialog.onclose = () => finish(dialog.returnValue === 'accept')
  confirmOpen.value = true
  try {
    dialog.showModal()
  } catch {
    finish(false)
    return
  }
  if (!item.cancelLabel) acceptBtn.focus?.()
}

export function confirmAction(title: string, message: string, danger = false, option?: DialogOption): Promise<boolean> {
  return new Promise(resolve => openDialog({
    title, message, danger, option, resolve,
    actionLabel: danger ? title : '确认', cancelLabel: '取消',
  }))
}

export function showNoticeDialog(title: string, message: string, actionLabel = ''): Promise<boolean> {
  title = title.trim() || '提示'
  message = message.trim()
  actionLabel = actionLabel.trim()
  const noticeKey = title + '\0' + message
  if (!message || activeNoticeKey === noticeKey || noticeQueue.some(item => item.noticeKey === noticeKey)) {
    return Promise.resolve(false)
  }
  return new Promise(resolve => {
    noticeQueue.push({
      title, message, noticeKey, resolve,
      actionLabel: actionLabel || '知道了', cancelLabel: actionLabel ? '知道了' : '',
    })
    if (!activeNoticeKey && noticeQueue.length === 1) drainNoticeQueue()
  })
}
