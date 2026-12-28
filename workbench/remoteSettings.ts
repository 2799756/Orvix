import qrCode from 'qrcode-generator'
import { computed, ref, watch } from 'vue'
import type { createApi } from './api'
import type { PanelState } from './panel'
import type { createSettings } from './settings'

export type RemoteMode = 'lan' | 'manual'
export interface RemoteRoute {
  mode: 'lan'
  origin: string
  label: string
}

export interface RemoteState {
  enabled: boolean
  paired: boolean
  mode: RemoteMode
  origin: string
  port: number
  remember: boolean
  invite: string
  fingerprint?: string
  pin: string
  code: string
}

const modeLabels: Record<RemoteMode, string> = {
  lan: '局域网',
  manual: '手动地址',
}

export function remoteSettings(
  state: PanelState,
  api: ReturnType<typeof createApi>,
  settings: ReturnType<typeof createSettings>,
) {
  const remoteVisible = computed(() => settings.globalSettingsOpen.value && settings.visibleSettings.value.has('remoteAccess'))
  const remote = ref<RemoteState>({
    enabled: false,
    paired: false,
    mode: 'lan',
    origin: '',
    port: 17836,
    remember: true,
    invite: '',
    pin: '',
    code: '',
  })
  const remoteTab = ref<'scan' | 'tail' | 'account' | 'install'>('scan')
  const deployRole = ref<'hub' | 'worker' | 'tail'>('hub')
  const deployTail = computed(() => deployRole.value === 'tail')
  const autoHTTPS = ref(false)
  const ownSTUN = ref(false)
  const linger = ref(true)
  const accountFull = ref(false)
  watch(deployRole, () => {
    sshHost.value = ''
    accountPassword.value = ''
    autoHTTPS.value = ownSTUN.value = accountFull.value = false
  })
  const phoneLink = ref('')
  const localOnly = ref(false)
  const phoneBusy = ref(false)
  let phoneTimer = 0
  let phoneSeq = 0
  async function phoneInvite(cancel = false) {
    const seq = ++phoneSeq
    phoneBusy.value = true
    accountError.value = ''
    phoneLink.value = ''
    clearTimeout(phoneTimer)
    try {
      const result = await api.apiRequest('/api/remote/account', 'POST', { action: cancel ? 'phoneCancel' : 'phoneInvite' })
      if (seq !== phoneSeq || cancel) return
      if (!result.link?.startsWith(account.value.origin + '/connect/phone#')) throw Error('无法生成登录二维码')
      phoneLink.value = result.link
      phoneTimer = window.setTimeout(() => { phoneLink.value = '' }, 120000)
    } catch (err) {
      if (seq === phoneSeq) accountError.value = err instanceof Error ? err.message : String(err)
    } finally { if (seq === phoneSeq) phoneBusy.value = false }
  }
  watch(() => remoteVisible.value && remoteTab.value === 'scan' && account.value.linked && !localOnly.value, visible => {
    if (!visible && (phoneLink.value || phoneBusy.value)) void phoneInvite(true)
  })
  const tail = ref({ enabled: false, origin: '', status: '', login: false, failed: false })
  const tailBusy = ref(false)
  const tailError = ref('')
  let tailPolling = false
  let accountPolling = false
  let remotePolling = false
  function applyTailState(raw?: Partial<typeof tail.value>) {
    tail.value = {
      enabled: !!raw?.enabled,
      origin: typeof raw?.origin === 'string' ? raw.origin : '',
      status: typeof raw?.status === 'string' ? raw.status : '',
      login: !!raw?.login,
      failed: !!raw?.failed,
    }
  }
  async function tailAction(action: 'tailStatus' | 'tailStart' | 'tailStop' | 'tailLogin' | 'tailOpen' | 'tailDNS', options?: { silent?: boolean }) {
    const background = action === 'tailStatus' && !!options?.silent
    if (background) {
      if (tailBusy.value || tailPolling) return
      tailPolling = true
      try {
        applyTailState(await api.apiRequest('/api/remote/account', 'POST', { action }))
      } catch {
        // 后台轮询静默忽略瞬时状态拉取异常，保留上次状态。
      } finally {
        tailPolling = false
      }
      return
    }
    if (tailBusy.value) return
    tailBusy.value = true
    if (action !== 'tailStatus') tailError.value = ''
    try {
      applyTailState(await api.apiRequest('/api/remote/account', 'POST', {
        action, ...(action === 'tailStart' ? { projects: projectIDs.value } : {}),
      }))
    } catch (err) {
      tailError.value = err instanceof Error ? err.message : String(err)
    } finally {
      tailBusy.value = false
    }
  }
  const tailTone = computed<'muted' | 'brand' | 'warn' | 'live' | 'danger'>(() => {
    const t = tail.value
    if (!t.enabled) return 'muted'
    if (t.failed) return 'danger'
    if (t.origin) return 'live'
    if (t.login) return 'warn'
    return 'brand'
  })
  const tailBadge = computed(() => {
    const t = tail.value
    if (!t.enabled) return '未开启'
    if (t.failed) return '连接异常'
    if (t.origin) return '在线'
    if (t.login) return '待授权'
    return '连接中'
  })
  const account = ref({ origin: '', user: '', name: '', linked: false, status: '' })
  const devices = ref<{ ID: string; Name: string; Online: boolean; Worker?: boolean }[]>([])
  const deviceSelf = ref('')
  const deviceBusy = ref(false)
  const deviceError = ref('')
  let deviceSeq = 0
  async function loadDevices(name = '') {
    if (deviceBusy.value || !account.value.linked) return
    const seq = ++deviceSeq
    deviceBusy.value = true
    deviceError.value = ''
    try {
      const result = await api.apiRequest('/api/remote/account', 'POST', { action: name ? 'openDevice' : 'devices', name })
      if (seq !== deviceSeq || name) return
      devices.value = result.devices || []
      deviceSelf.value = result.self
    } catch (err) {
      if (seq === deviceSeq) deviceError.value = err instanceof Error ? err.message : String(err)
    } finally { if (seq === deviceSeq) deviceBusy.value = false }
  }
  watch(() => remoteVisible.value && remoteTab.value === 'account' && account.value.linked, shown => {
    ++deviceSeq
    deviceBusy.value = false
    devices.value = []
    deviceError.value = ''
    if (shown) void loadDevices()
  })
  const accountPassword = ref('')
  const sshHost = ref('')
  const sshPort = ref(22)
  const accountBusy = ref(false)
  const accountError = ref('')
  const installMessage = ref('')
  const remoteBusy = ref(false)
  const remoteError = ref('')
  const remoteLink = ref('')
  const remoteRoutes = ref<RemoteRoute[]>([])
  const remoteDiscovering = ref(false)

  let until = 0
  let discoverSeq = 0
  let portTimer = 0
  let routePickedByUser = false
  let selectedRouteMode: RemoteMode | '' = ''
  let selectedRouteLabel = ''
  let manualOriginDraft = ''

  const remoteQR = computed(() => {
    const link = remoteTab.value === 'tail' ? tail.value.origin : phoneLink.value || remoteLink.value
    if (!link) return ''
    try {
      const code = qrCode(0, 'M')
      code.addData(link)
      code.make()
      return code.createDataURL(4)
    } catch {
      return ''
    }
  })

  const projectIDs = computed(() => {
    const ids = state.projects.value.map(p => p.ID).filter(Boolean)
    const current = state.project.value?.ID
    return current && ids.includes(current) ? [current, ...ids.filter(id => id !== current)] : ids
  })

  const canStartRemote = computed(() => {
    const r = remote.value
    return !r.enabled &&
      projectIDs.value.length > 0 &&
      !!r.origin.trim() &&
      Number.isInteger(r.port) &&
      r.port >= 1 && r.port !== 443 &&
      r.port <= 65535
  })

  function remoteModeLabel(mode: string) {
    return modeLabels[mode as RemoteMode] || mode || '手动地址'
  }

  function selectRemoteRoute(route: RemoteRoute) {
    if (remote.value.enabled || remoteBusy.value) return
    if (remote.value.mode === 'manual' && remote.value.origin.trim()) {
      manualOriginDraft = remote.value.origin.trim()
    }
    routePickedByUser = true
    remote.value.mode = route.mode
    remote.value.origin = route.origin
    selectedRouteMode = route.mode
    selectedRouteLabel = route.label
  }

  function selectRemoteOrigin(origin: string) {
    const route = remoteRoutes.value.find(item => item.origin === origin)
    if (route) selectRemoteRoute(route)
    else selectManualRoute()
  }

  function selectManualRoute() {
    if (remote.value.enabled || remoteBusy.value) return
    routePickedByUser = true
    const wasDiscovered = remoteRoutes.value.some(r => r.origin === remote.value.origin)
    remote.value.mode = 'manual'
    if (wasDiscovered) remote.value.origin = manualOriginDraft
  }

  function onManualOriginInput(value: string) {
    remote.value.origin = value.trim()
    if (remote.value.mode === 'manual') manualOriginDraft = remote.value.origin
  }

  async function discoverRoutes() {
    if (remote.value.enabled) return
    const port = Number.isInteger(remote.value.port) && remote.value.port >= 1 && remote.value.port <= 65535
      ? remote.value.port
      : 17836
    const seq = ++discoverSeq
    remoteDiscovering.value = true
    try {
      const result = await api.apiRequest<{ routes?: RemoteRoute[] }>('/api/remote', 'POST', { action: 'discover', port })
      if (seq !== discoverSeq || remote.value.enabled) return
      const routes = Array.isArray(result?.routes)
        ? result.routes.filter((r): r is RemoteRoute =>
            !!r && r.mode === 'lan' && typeof r.origin === 'string' && !!r.origin.trim())
          .map(r => ({ mode: r.mode, origin: r.origin.trim(), label: String(r.label || modeLabels[r.mode]) }))
        : []
      remoteRoutes.value = routes
      if (remote.value.mode === 'manual' && (routePickedByUser || manualOriginDraft)) {
        return
      }
      if (!routes.length) {
        if (remote.value.mode !== 'manual') {
          remote.value.mode = 'manual'
          remote.value.origin = manualOriginDraft
        }
        return
      }
      const matched =
        (remote.value.origin ? routes.find(r => r.mode === remote.value.mode && r.origin === remote.value.origin) : undefined) ||
        (selectedRouteMode && selectedRouteLabel ? routes.find(r => r.mode === selectedRouteMode && r.label === selectedRouteLabel) : undefined) ||
        (routePickedByUser && selectedRouteMode ? routes.find(r => r.mode === selectedRouteMode) : undefined) ||
        routes[0]
      remote.value.mode = matched.mode
      remote.value.origin = matched.origin
      selectedRouteMode = matched.mode
      selectedRouteLabel = matched.label
    } catch {
      if (seq !== discoverSeq || remote.value.enabled) return
      remoteRoutes.value = []
      if (remote.value.mode !== 'manual') {
        remote.value.mode = 'manual'
        remote.value.origin = manualOriginDraft
      }
    } finally {
      if (seq === discoverSeq) remoteDiscovering.value = false
    }
  }

  watch(() => remote.value.port, (port, oldPort) => {
    if (typeof window === 'undefined' || !remoteVisible.value || remote.value.enabled || port === oldPort) return
    window.clearTimeout?.(portTimer)
    if (!Number.isInteger(port) || port < 1 || port > 65535) return
    if (typeof window.setTimeout === 'function') {
      portTimer = window.setTimeout(() => {
        if (remoteVisible.value && !remote.value.enabled) void discoverRoutes()
      }, 220)
    }
  })

  async function remoteAction(action: string, options?: { silent?: boolean }) {
    const background = action === 'status' && !!options?.silent
    if (background) {
      if (remoteBusy.value || remotePolling) return
      remotePolling = true
    } else {
      if (remoteBusy.value) return
      remoteBusy.value = true
      if (!options?.silent) remoteError.value = ''
    }
    try {
      const prev = remote.value
      const raw = await api.apiRequest<Partial<RemoteState>>('/api/remote', 'POST', {
        action,
        mode: prev.mode,
        origin: prev.origin.trim(),
        port: prev.port,
        project: action === 'start' ? projectIDs.value[0] : undefined,
        projects: action === 'start' ? projectIDs.value : undefined,
        remember: !!prev.remember,
        code: prev.code,
        grants: action === 'start' ? { fullAccess: true } : undefined,
      })
      const data: RemoteState = {
        enabled: !!raw?.enabled,
        paired: !!raw?.paired,
        mode: raw?.mode === 'lan' || raw?.mode === 'manual' ? raw.mode : prev.mode,
        origin: typeof raw?.origin === 'string' ? raw.origin : '',
        port: typeof raw?.port === 'number' && raw.port > 0 ? raw.port : prev.port,
        remember: typeof raw?.remember === 'boolean' ? raw.remember : prev.remember,
        invite: typeof raw?.invite === 'string' ? raw.invite : '',
        pin: typeof raw?.pin === 'string' ? raw.pin : '',
        code: typeof raw?.code === 'string' ? raw.code : '',
      }
      if (!data.enabled && !data.origin) {
        data.mode = prev.mode
        data.origin = prev.origin
        data.port = prev.port
        data.remember = prev.remember
      }
      if (data.invite) {
        until = Date.now() + 120000
        // 只在局域网邀请的片段中携带证书指纹，原生客户端扫码后核对服务器证书。
        const fingerprint = data.mode === 'lan' && /^[0-9a-f]{64}$/i.test(raw?.fingerprint || '')
          ? '&sha256=' + raw?.fingerprint : ''
        remoteLink.value = data.origin + '/#invite=' + data.invite + fingerprint
        data.invite = ''
      }
      if (!data.enabled || data.code || data.paired || action === 'cancel' || action === 'revoke' || action === 'stop' || Date.now() >= until) {
        remoteLink.value = ''
        if (!data.enabled || action === 'revoke' || action === 'stop') until = 0
      }
      remote.value = data
      if (action === 'stop' && remoteVisible.value) void discoverRoutes()
    } catch (err) {
      if (!options?.silent) remoteError.value = String(err instanceof Error ? err.message : err)
    } finally {
      if (background) remotePolling = false
      else remoteBusy.value = false
    }
  }

  async function accountAction(action: 'status' | 'open' | 'connect' | 'disconnect' | 'install' | 'tailCheck', options?: { silent?: boolean }) {
    const background = action === 'status' && !!options?.silent
    if (background) {
      if (accountBusy.value || accountPolling) return
      accountPolling = true
    } else {
      if (accountBusy.value) return
      accountBusy.value = true
      if (action !== 'status') { accountError.value = ''; installMessage.value = '' }
    }
    try {
      const { origin, user, name } = account.value
      const credentials = action === 'connect' || (action === 'install' && !deployTail.value)
      const result = await api.apiRequest('/api/remote/account', 'POST', {
        action, origin: origin.trim(),
        ...(credentials ? { user: user.trim(), password: accountPassword.value } : {}),
        ...(action === 'connect' ? { name: name.trim(), projects: projectIDs.value } : {}),
        ...(action === 'install' || action === 'tailCheck' ? { ssh: sshHost.value.trim(), port: sshPort.value, join: deployRole.value === 'worker', tailscale: deployTail.value, autoHTTPS: deployRole.value === 'hub' && autoHTTPS.value, stun: deployRole.value === 'hub' && ownSTUN.value, linger: linger.value, accountFull: deployRole.value !== 'hub' && accountFull.value } : {}),
      })
      if (action === 'connect' || action === 'disconnect') localOnly.value = false
      if (action === 'install' || action === 'tailCheck') {
        installMessage.value = result.message
        if (deployRole.value === 'hub') deployRole.value = 'worker'
        else if (!deployTail.value) remoteTab.value = 'account'
      } else if (action !== 'open') {
        if (result.message) installMessage.value = result.message
        if (result.linked) account.value = result
        else account.value = { ...account.value, linked: false, status: '', name: account.value.name || result.name || '' }
      }
    } catch (err) {
      if (action !== 'status') accountError.value = err instanceof Error ? err.message : String(err)
    } finally {
      if (action === 'connect' || action === 'install') accountPassword.value = ''
      if (background) accountPolling = false
      else accountBusy.value = false
    }
  }

  const accountTone = computed<'muted' | 'brand' | 'warn' | 'live'>(() => {
    if (!account.value.linked) return 'muted'
    if (account.value.status === '在线') return 'live'
    if (account.value.status === '正在连接') return 'brand'
    return 'warn'
  })
  const scanTabDot = computed(() => {
    const r = remote.value
    if (!r.enabled) return ''
    return r.code ? 'warn' : r.paired ? 'live' : 'brand'
  })
  const tailTabDot = computed(() => (tail.value.enabled ? tailTone.value : ''))
  const accountTabDot = computed(() => (account.value.linked ? accountTone.value : ''))

  watch(remoteTab, tab => {
    if (tab === 'install' && account.value.linked && deployRole.value === 'hub') deployRole.value = 'worker'
    if (tab === 'tail') void tailAction('tailStatus', { silent: true })
    if (tab === 'account') void accountAction('status', { silent: true })
    if (tab === 'scan' || tab === 'tail') installMessage.value = ''
    accountError.value = ''
    accountPassword.value = ''
  })

  watch(remoteVisible, async (shown, _, cleanup) => {
    if (!shown) return
    let active = true
    let poll = 0
    cleanup(() => {
      active = false
      accountPassword.value = ''
      if (typeof window !== 'undefined') {
        window.clearInterval?.(poll)
        window.clearTimeout?.(portTimer)
      }
    })
    void accountAction('status', { silent: true })
    void tailAction('tailStatus', { silent: true })
    await remoteAction('status', { silent: true })
    if (!active) return
    if (!remote.value.enabled) void discoverRoutes()
    if (typeof window !== 'undefined' && typeof window.setInterval === 'function') {
      poll = window.setInterval(() => {
        if (!document.hidden && remoteTab.value === 'tail' && tail.value.enabled && !tail.value.failed) void tailAction('tailStatus', { silent: true })
        if (!document.hidden && remoteTab.value === 'account' && account.value.linked) void accountAction('status', { silent: true })
        if (!document.hidden && (remoteLink.value || remote.value.code || remote.value.pin)) void remoteAction('status', { silent: true })
      }, 2500)
    }
  })

  async function copyRemoteLink() {
    await api.copyPlainText(remoteLink.value, '已复制一次性邀请链接')
  }

  return {
    devices, deviceBusy, deviceSelf, deviceError, loadDevices,
    phoneLink, phoneBusy, phoneInvite, localOnly,
    tail, tailBusy, tailAction, tailError, tailTone, tailBadge, deployTail, deployRole, autoHTTPS, ownSTUN, linger, accountFull,
    copyTailLink: () => api.copyPlainText(tail.value.origin, '已复制私网地址'),
    copyAccountOrigin: () => api.copyPlainText(account.value.origin, '已复制服务器地址'),
    accountTone, scanTabDot, tailTabDot, accountTabDot,
    remote,
    remoteVisible,
    remoteTab, account, accountAction, accountBusy, accountPassword, accountError, sshHost, sshPort, installMessage,
    remoteQR,
    remoteRoutes,
    remoteDiscovering,
    discoverRoutes,
    selectRemoteOrigin,
    selectRemoteRoute,
    selectManualRoute,
    onManualOriginInput,
    remoteError,
    remoteBusy,
    remoteAction,
    remoteLink,
    copyRemoteLink,
    canStartRemote,
    remoteModeLabel,
  }
}
