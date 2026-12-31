import type { OutputPane } from './output'

// 每个日志栏独立持有连接和重试计时器，断线时由桌面快照接管。
export function createLogStream(pane: OutputPane, onTarget: (tasks: string, reset: boolean) => void, fallback: () => void) {
  let target = ''
  let source: EventSource | null = null
  let retry: number | undefined

  function close(preserveTarget = false) {
    if (retry !== undefined) window.clearTimeout(retry)
    retry = undefined
    const previous = source
    source = null
    previous?.close()
    if (!preserveTarget) target = ''
  }

  function sync(tasks: string, force = false) {
    if (!tasks) return close()
    const reset = force || tasks !== target
    if (!reset && (source || retry !== undefined)) return
    close()
    target = tasks
    if (reset) pane.reset()
    onTarget(tasks, reset)
    const since = !reset && Number.isSafeInteger(pane.lastId) && pane.lastId > 0 ? pane.lastId : 0
    const url = `/api/logs/stream?tasks=${encodeURIComponent(tasks)}&since=${since}&prev=0`

    function reconnect() {
      // 先登记重试，再请求快照，避免同步回调立即重新建连。
      retry = window.setTimeout(() => {
        retry = undefined
        if (target === tasks && !document.hidden) sync(tasks)
      }, 3000)
      fallback()
    }

    let es: EventSource
    try {
      es = new EventSource(url)
    } catch {
      reconnect()
      return
    }
    source = es
    function listen<T>(type: string, receive: (event: T) => void) {
      es.addEventListener(type, (message: MessageEvent) => {
        if (source !== es) return
        try {
          const event = JSON.parse(message.data)
          if (event && typeof event === 'object' && !Array.isArray(event)) receive(event)
        } catch { /* 单帧格式异常不影响后续日志 */ }
      })
    }
    listen('log-snapshot', pane.receiveSnapshot)
    listen('log-append', pane.receiveAppend)
    listen('log-reset', pane.receiveReset)
    es.onerror = () => {
      if (source !== es) return
      close(true)
      if (!document.hidden) reconnect()
    }
  }

  return { sync, close, get connected() { return source !== null } }
}
