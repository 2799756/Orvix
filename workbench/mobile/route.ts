import { ref } from 'vue'
import { openPeer } from './peer'

// The account stream owns the short-lived LAN credential. Never put it in a URL.
type Offer = { origin: string; proof: string; token: string }
export type RemoteStream = Pick<EventSource, 'close' | 'onerror'> & EventTarget

export function workspaceRoute(prefix: string, reconnect: () => void) {
  type Path = 'relay' | 'lan' | 'rtc'
  const label = ref('直连')
  const latency = ref<number>()
  let active: Path = 'relay'
  let offer: EventSource | undefined
  let direct: Offer | undefined
  let peer: ReturnType<typeof openPeer> | undefined
  let monitor = 0
  let retryDirect: (() => void) | undefined
  let generation = 0
  let sample = 0
  let hub = false
  const ping = prefix + '/remote/v1/ping'

  function stop() {
    generation++
    sample++
    clearTimeout(monitor)
    monitor = 0
    retryDirect = undefined
    peer?.close()
    peer = undefined
    offer?.close()
    offer = undefined
    direct = undefined
    active = 'relay'
    latency.value = undefined
    label.value = hub ? '服务器中转' : '直连'
  }
  async function measure(path: Path) {
    const init: RequestInit = { cache: 'no-store', signal: AbortSignal.timeout(2500) }
    const begin = performance.now()
    try {
      const res = path === 'rtc' ? await peer!.request(ping, init)
        : path === 'lan' ? await fetch(direct!.origin + '/account/remote/v1/ping', {
          ...init, credentials: 'omit', redirect: 'error', headers: { Authorization: 'Bearer ' + direct!.token },
        }) : await fetch(ping, init)
      if (res.status !== 204) return Infinity
      return Math.max(1, Math.round(performance.now() - begin))
    } catch { return Infinity }
  }
  function select(next: Path, ms?: number) {
    const changed = next !== active
    active = next
    label.value = next === 'lan' ? '局域网直连' : next === 'rtc' ? 'P2P 直连' : hub ? '服务器中转' : '直连'
    latency.value = ms
    if (changed) reconnect()
  }
  async function compare() {
    clearTimeout(monitor)
    const seq = ++sample
    const paths: Path[] = ['relay']
    if (direct) paths.push('lan')
    if (peer?.active) paths.push('rtc')
    const times = await Promise.all(paths.map(measure))
    if (seq !== sample || document.hidden) return
    const best = Math.min(...times)
    if (Number.isFinite(best)) {
      // Prefer direct transport on a near tie; avoid switching for normal jitter.
      const limit = best + Math.max(12, best * 0.12)
      const chosen = (['lan','rtc','relay'] as Path[]).find(p => times[paths.indexOf(p)] <= limit)!
      select(chosen, times[paths.indexOf(chosen)])
    } else if (active !== 'relay') select('relay')
    monitor = window.setTimeout(() => {
      monitor = 0
      if (document.hidden) return
      if (!offer && !peer && retryDirect) retryDirect()
      else void compare()
    }, 45000)
  }
  function start(csrf: string, isHub: boolean, stun: boolean, initial: number) {
    if (offer || peer || monitor) return
    hub = isHub
    select('relay', initial)
    if (!hub) return
    retryDirect = () => start(csrf, isHub, stun, latency.value || initial)
    const current = generation
    const channel = offer = new EventSource(prefix + '/remote/v1/route')
    channel.onerror = () => {
      if (offer !== channel) return
      channel.close()
      offer = direct = undefined
      if (active === 'lan') select('relay')
      void compare()
    }
    channel.onmessage = async event => {
      try {
        const candidate: Offer = JSON.parse(event.data)
        const url = new URL(candidate.origin)
        if (url.protocol !== 'https:' || url.origin !== candidate.origin || !candidate.proof || !candidate.token) throw Error()
        const probe = await fetch(candidate.origin + '/account/probe', {
          credentials: 'omit', cache: 'no-store', redirect: 'error', signal: AbortSignal.timeout(1600),
        })
        if (!probe.ok || (await probe.json()).proof !== candidate.proof) throw Error()
        if (offer !== channel) return
        direct = candidate
        void compare()
      } catch { channel.close(); if (offer === channel) offer = undefined }
    }
    if (csrf && window.RTCPeerConnection && location.protocol === 'https:') {
      try {
        peer = openPeer(prefix, csrf, stun, () => void compare(), () => {
          if (generation !== current) return
          peer = undefined
          if (active === 'rtc') select('relay')
          void compare()
        })
      } catch { peer = undefined }
    }
    void compare()
  }

  function fallback() {
    const retry = retryDirect
    stop()
    reconnect()
    if (retry && !document.hidden) {
      monitor = window.setTimeout(() => {
        monitor = 0
        if (!document.hidden) retry()
      }, 45000)
    }
  }

  async function request(path: string, init: RequestInit) {
    const rtc = active === 'rtc' ? peer : undefined
    if (rtc?.active && path.startsWith(prefix + '/remote/v1/')) {
      try { return await rtc.request(path, init) }
      catch (err) {
        if (init.signal?.aborted) throw err
        if (peer === rtc) fallback()
        if (init.method === 'POST') throw err
      }
    }
    const current = active === 'lan' ? direct : undefined
    if (current && path.startsWith(prefix + '/remote/v1/')) {
      const headers = new Headers(init.headers)
      headers.set('Authorization', 'Bearer ' + current.token)
      try {
        const res = await fetch(current.origin + '/account' + path.slice(prefix.length), {
          ...init, headers, credentials: 'omit', redirect: 'error',
        })
        if (res.status !== 401 && res.status !== 403) return res
      } catch (err) {
        if (init.signal?.aborted) throw err
        if (direct === current) fallback()
        // A submitted command may already have run. The caller queries its request ID.
        if (init.method === 'POST') throw err
      }
      if (direct === current) fallback()
    }
    return fetch(path, init)
  }

  function events(path: string): RemoteStream {
    if (active === 'relay') return new EventSource(path)
    const controller = new AbortController()
    const stream: RemoteStream = Object.assign(new EventTarget(), {
      close: () => controller.abort(), onerror: null as EventSource['onerror'],
    })
    // Native EventSource cannot send Authorization. Orvix emits one JSON data line per frame.
    void (async () => {
      const response = await request(path, { cache: 'no-store', signal: controller.signal })
      if (!response.ok || !response.body) throw Error()
      const reader = response.body.pipeThrough(new TextDecoderStream()).getReader()
      let buffer = ''
      while (!controller.signal.aborted) {
        const { done, value } = await reader.read()
        if (done) break
        buffer += value
        let end: number
        while ((end = buffer.indexOf('\n\n')) >= 0) {
          const lines = buffer.slice(0, end).split('\n')
          buffer = buffer.slice(end + 2)
          const field = (key: string) => lines.find(line => line.startsWith(key + ':'))?.slice(key.length + 1).trimStart()
          const event = field('event')
          if (event) stream.dispatchEvent(new MessageEvent(event, { data: field('data'), lastEventId: field('id') }))
        }
      }
    })().catch(() => {}).finally(() => {
      if (!controller.signal.aborted) {
        // Reopen immediately on the relay with the last applied event cursor.
        fallback()
      }
    })
    return stream
  }
  return { start, stop, request, events, label, latency }
}
