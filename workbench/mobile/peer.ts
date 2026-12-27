// Signaling stays on the authenticated account connection for the lifetime
// of the peer. Requests continue over the hub while ICE checks are running.
export function openPeer(prefix: string, csrf: string, stun: boolean, ready: () => void, lost: () => void) {
  const loopback = ['localhost', '127.0.0.1', '[::1]'].includes(location.hostname)
  const pc = new RTCPeerConnection({ iceServers: !stun || loopback ? [] : [{ urls: 'stun:' + location.hostname + ':3478' }] })
  const lifetime = new AbortController()
  const control = pc.createDataChannel('control')
  let active = false
  const timeout = window.setTimeout(fail, 14000)
  function close() {
    clearTimeout(timeout)
    active = false
    lifetime.abort()
    pc.close()
  }
  function fail() {
    if (lifetime.signal.aborted) return
    close()
    lost()
  }
  control.onopen = () => {
    if (lifetime.signal.aborted) return
    clearTimeout(timeout)
    active = true
    ready()
  }
  control.onclose = fail
  pc.onconnectionstatechange = () => {
    if (['failed', 'disconnected', 'closed'].includes(pc.connectionState)) fail()
  }
  async function signal() {
    await pc.setLocalDescription(await pc.createOffer())
    if (pc.iceGatheringState !== 'complete') {
      await new Promise<void>(resolve => {
        const timer = setTimeout(resolve, 3000)
        pc.onicegatheringstatechange = () => {
          if (pc.iceGatheringState === 'complete') { clearTimeout(timer); resolve() }
        }
      })
    }
    const res = await fetch(prefix + '/remote/v1/rtc', {
      method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf },
      body: JSON.stringify(pc.localDescription), signal: lifetime.signal, redirect: 'error',
    })
    if (!res.ok || !res.body) throw Error()
    const reader = res.body.pipeThrough(new TextDecoderStream()).getReader()
    let buf = ''
    let answered = false
    while (!lifetime.signal.aborted) {
      const part = await reader.read()
      if (part.done) throw Error()
      if (answered) continue
      buf += part.value
      if (buf.length > 131072) throw Error()
      const end = buf.indexOf('\n')
      if (end < 0) continue
      if (!buf.startsWith('data: ')) throw Error()
      await pc.setRemoteDescription(JSON.parse(buf.slice(6, end)))
      answered = true
    }
  }
  void signal().catch(fail)

  function request(path: string, init: RequestInit) {
    return new Promise<Response>((resolve, reject) => {
      const dc = pc.createDataChannel('request')
      dc.binaryType = 'arraybuffer'
      let output: ReadableStreamDefaultController<Uint8Array> | undefined
      let done = false
      const timer = window.setTimeout(abort, path.split('?')[0].endsWith('/remote/v1/file') ? 120000 : 20000)
      function finish() {
        done = true
        clearTimeout(timer)
        init.signal?.removeEventListener('abort', abort)
        lifetime.signal.removeEventListener('abort', abort)
        dc.close()
      }
      function abort() {
        if (done) return
        finish()
        const err = init.signal?.reason || new Error('直连已断开')
        output?.error(err)
        reject(err)
      }
      if (init.signal?.aborted || lifetime.signal.aborted) { abort(); return }
      init.signal?.addEventListener('abort', abort)
      lifetime.signal.addEventListener('abort', abort)
      dc.onerror = dc.onclose = abort
      dc.onopen = () => {
        void (async () => {
          dc.send(JSON.stringify({ method: init.method || 'GET', path: path.slice(prefix.length), csrf: new Headers(init.headers).get('X-CSRF-Token') || '' }))
          const body = new TextEncoder().encode(String(init.body || ''))
          for (let i = 0; i < body.length; i += 16384) {
            while (!done && dc.bufferedAmount > 524288) await new Promise(resolve => setTimeout(resolve, 10))
            if (done) return
            dc.send(body.subarray(i, i + 16384))
          }
          dc.send('end')
        })().catch(abort)
      }
      dc.onmessage = event => {
        if (done) return
        try {
          if (!output) {
            const meta = JSON.parse(event.data)
            const stream = new ReadableStream<Uint8Array>({ start(c) { output = c }, cancel: finish })
            if (meta.type?.startsWith('text/event-stream')) clearTimeout(timer)
            resolve(new Response([204, 205, 304].includes(meta.status) ? null : stream,
              { status: meta.status, headers: { 'Content-Type': meta.type } }))
          } else if (event.data === 'end') {
            output.close()
            finish()
          } else output.enqueue(new Uint8Array(event.data))
        } catch { abort() }
      }
    })
  }
  return { close, request, get active() { return active } }
}
