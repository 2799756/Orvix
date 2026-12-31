const { test } = require('node:test')
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const os = require('node:os')
const { spawnSync } = require('node:child_process')
const { pathToFileURL } = require('node:url')

// 核对不同桌面分辨率与大字号下底部状态栏在 Antigravity 四窗口额度时的单行与渐进折行布局。
test('底部状态栏浏览器：主流桌面宽度保持单行不截断，窄窗渐进折行', () => {
  const exe = [process.env.PROGRAMFILES, process.env['PROGRAMFILES(X86)']].filter(Boolean)
    .flatMap(root => ['Google/Chrome/Application/chrome.exe', 'Microsoft/Edge/Application/msedge.exe'].map(p => path.join(root, p)))
    .find(p => fs.existsSync(p))
  assert.ok(exe, '未找到 Chrome 或 Edge')

  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'orvix-statusbar-'))
  try {
    for (const name of ['ui.js', 'ui.css', 'mascot.png']) {
      fs.copyFileSync(path.join(__dirname, 'assets', name), path.join(dir, name))
    }
    const html = path.join(dir, 'check.html')
    fs.writeFileSync(html, `<!doctype html>
<meta charset=utf-8>
<link rel=stylesheet href=ui.css>
<style>* { transition: none !important; }</style>
<div id=app></div>
<script>
window.__orvixShell = true
window.chrome = { webview: { postMessage() {} } }
window.EventSource = class {
  constructor() { setTimeout(() => this.onopen?.(), 1) }
  addEventListener() {}
  close() {}
}
let branchName = 'main'
let dirtyCount = 0
let aheadCount = 0
window.fetch = async (url) => {
  if (String(url).includes('/api/git/status')) {
    return new Response(JSON.stringify({ IsRepo: true, Branch: branchName, Dirty: dirtyCount, Staged: 0, Ahead: aheadCount, Behind: 0 }), {
      headers: { 'Content-Type': 'application/json' }
    })
  }
  return new Response('{}', { headers: { 'Content-Type': 'application/json' } })
}
</script>
<script src=ui.js></script>
<script>
const wait = (ms = 60) => new Promise(r => setTimeout(r, ms))
;(async () => {
  const now = Date.now()
  const push = (lead, limits, running = false) => {
    receiveWorkspace({
      State: { Projects: [{ ID: 'p', Name: 'ruoyi_egg_vue' }] },
      Selected: 1,
      Chats: [{
        ID: 1, Project: 'p', Title: '布局检查', Lead: lead, Status: running ? '进行中' : '已完成',
        Started: now, Partial: '',
        Stats: [{ Agent: lead, ContextSize: 100000, ContextUsed: 8000, ContextParts: { System: 1500, Chat: 3500, Tools: 2100, BuiltinTools: 1200, OrvixTools: 700, OtherMCP: 200, Attachments: 120 } }]
      }],
      WeekTokens: [0, 0, 0, 0, 0, 0, 6400000],
      TotalTokens: 328900000,
      Limits: limits,
    })
  }
  const agyLimits = [
    { Agent: 'Antigravity', Name: 'Gemini Models weekly', Remaining: 89.4, Reset: now + (5 * 24 + 21) * 3600_000 },
    { Agent: 'Antigravity', Name: 'Gemini Models 5h', Remaining: 59, Reset: now + (1 * 60 + 19) * 60_000 },
    { Agent: 'Antigravity', Name: 'Claude and GPT models weekly', Remaining: 50, Reset: now + (24 + 4) * 3600_000 },
    { Agent: 'Antigravity', Name: 'Claude and GPT models 5h', Remaining: 100, Reset: 0 },
  ]
  const agyAllCountdownLimits = [
    ...agyLimits.slice(0, 3),
    { Agent: 'Antigravity', Name: 'Claude and GPT models 5h', Remaining: 76, Reset: now + (3 * 60 + 45) * 60_000 },
  ]
  push('Antigravity', agyLimits)
  await wait(240)

  const app = document.querySelector('.appShell')
  const measure = async (width, fontSize = '') => {
    if (fontSize) document.documentElement.dataset.fontSize = fontSize
    else delete document.documentElement.dataset.fontSize
    app.style.width = width + 'px'
    await wait(35)
    const bar = document.querySelector('.appStatusBar')
    const r = el => el ? el.getBoundingClientRect() : null
    const barR = r(bar)
    if (Math.abs(barR.width - width) > 1) throw Error('状态栏未应用测试宽度 ' + width + '，实际 ' + barR.width)
    const leftR = r(bar.querySelector('.statusBarLeft'))
    const gitR = r(bar.querySelector('.statusGit'))
    const ctxR = r(bar.querySelector('.ctxMiniChip'))
    const usageR = r(bar.querySelector('.usageDetails'))
    const quotaR = r(bar.querySelector('.statusQuotaGroup'))
    const refreshR = r(bar.querySelector('.quotaRefresh'))
    const pills = [...bar.querySelectorAll('.usageWindow')].map(el => ({
      text: el.innerText.replace(/\\s+/g, ' ').trim(),
      w: Math.round(el.getBoundingClientRect().width),
      top: Math.round(el.getBoundingClientRect().top),
      right: Math.round(el.getBoundingClientRect().right),
    }))
    const visibleTimes = [...bar.querySelectorAll('.quotaTime')].filter(el => getComputedStyle(el).display !== 'none').length
    return {
      width,
      fontSize: fontSize || 'md',
      barH: Math.round(barR.height),
      sameRow: Boolean(usageR && quotaR && Math.abs(usageR.top - quotaR.top) <= 6),
      overflow: bar.scrollWidth > bar.clientWidth + 1,
      ctxVisible: Boolean(ctxR && leftR && ctxR.width > 40 && ctxR.right <= leftR.right + 1),
      gitVisible: Boolean(gitR && leftR && gitR.width >= 30 && gitR.right <= leftR.right + 1),
      refreshVisible: Boolean(refreshR && refreshR.right <= barR.right + 1),
      pillRows: new Set(pills.map(p => p.top)).size,
      pillCount: pills.length,
      visibleTimes,
      pills,
    }
  }

  const out = { standard: [], large: [], allCountdownLarge: [], longBranch: [], codex: [] }
  for (const w of [1920, 1706, 1600, 1536, 1440, 1366, 1280, 1080, 960, 860, 720, 540]) {
    out.standard.push(await measure(w))
  }
  for (const w of [1600, 1536, 1440, 1280, 960, 720, 540]) {
    out.large.push(await measure(w, 'lg'))
  }
  // 四个窗口均带倒计时且开启大字号，核对边界无裁剪。
  push('Antigravity', agyAllCountdownLimits)
  await wait(80)
  for (const w of [1600, 1536, 1440, 1280, 960]) {
    out.allCountdownLarge.push(await measure(w, 'lg'))
  }
  // 超长分支名 + 修改数 + 领先提交数：核对分支截断而不挤掉上下文胶囊。
  branchName = 'feat/very-long-branch-name-for-status-bar-layout-check'
  dirtyCount = 4
  aheadCount = 2
  receiveWorkspace({
    State: { Projects: [{ ID: 'p2', Name: 'demo2' }], Select: 'p2' },
    Selected: 2,
    Chats: [{
      ID: 2, Project: 'p2', Title: '长分支', Lead: 'Antigravity', Status: '已完成',
      Stats: [{ Agent: 'Antigravity', ContextSize: 100000, ContextUsed: 8000 }]
    }],
    WeekTokens: [0, 0, 0, 0, 0, 0, 6400000],
    TotalTokens: 328900000,
    Limits: agyLimits,
  })
  await wait(200)
  for (const w of [1600, 1536, 1280, 960]) {
    out.longBranch.push(await measure(w))
  }
  // Codex 两窗口保持单行，不受四窗口规则干扰。
  push('Codex', [
    { Agent: 'Codex', Name: '5 小时', Remaining: 84, Reset: now + 2 * 3600_000 },
    { Agent: 'Codex', Name: '每周', Remaining: 92, Reset: now + 3 * 24 * 3600_000 },
  ])
  await wait(80)
  for (const w of [1600, 1280, 960]) {
    out.codex.push(await measure(w))
  }

  const speed = () => document.querySelector('.statusTPS')
  const checkIdle = () => {
    if (speed()?.textContent !== 'TPS ≈ 0') throw Error('空闲时应显示 TPS ≈ 0')
  }
  checkIdle()
  push('Antigravity', agyLimits, true)
  await wait()
  const chip = document.querySelector('.ctxMiniChip')
  chip.focus()
  chip.click()
  await wait()
  const dialog = document.querySelector('.contextDialog[open]')
  if (!dialog || dialog.querySelectorAll('.contextRow').length !== 5 || dialog.querySelector('.primaryBtn') ||
      dialog.scrollWidth > dialog.clientWidth || !dialog.contains(document.activeElement)) throw Error('运行中上下文分析异常')
  const sources = dialog.querySelector('.contextSources')
  if (sources?.children.length !== 3 || !sources.innerText.includes('Antigravity 内置工具') ||
      !sources.innerText.includes('Orvix 工具') || sources.scrollWidth > sources.clientWidth) throw Error('工具来源显示异常')
  dialog.querySelector('button').click()
  await wait()
  if (document.activeElement !== chip) throw Error('关闭上下文分析后焦点丢失')
  receiveDelta(1, '首包')
  await wait(100)
  receiveDelta(1, '实时输出速度测试'.repeat(5))
  await wait(1000)
  checkIdle()
  await wait(950)
  if (speed()?.textContent !== 'TPS ≈ 20.0') throw Error('两秒输出速度异常 ' + speed()?.textContent)
  for (const width of [1536, 1280, 960, 720, 540]) {
    const row = await measure(width)
    if (row.overflow || !row.ctxVisible || !row.gitVisible || speed().getBoundingClientRect().right > speed().parentElement.getBoundingClientRect().right + 1)
      throw Error('速度栏裁剪 ' + width + JSON.stringify(row))
  }
  await wait(2200)
  checkIdle()
  receiveDelta(1, '恢复')
  await wait(150)
  receiveDelta(1, '继续输出')
  await wait(1900)
  if (speed()?.textContent !== 'TPS ≈ 2.0') throw Error('继续输出后没有恢复速度')
  push('Antigravity', agyLimits)
  await wait()
  checkIdle()
  const pre = document.createElement('pre')
  pre.id = 'report'
  pre.textContent = JSON.stringify(out)
  document.body.appendChild(pre)
  document.title = 'OK'
})().catch(e => { document.title = 'ERR:' + e.message })
</script>`)

    const res = spawnSync(exe, [
      '--headless=new', '--disable-gpu', '--no-first-run', '--disable-background-networking',
      '--user-data-dir=' + path.join(dir, 'profile'),
      '--window-size=2000,800', '--virtual-time-budget=12000', '--dump-dom',
      pathToFileURL(html).href,
    ], { encoding: 'utf8', windowsHide: true, timeout: 30000, maxBuffer: 16 << 20 })
    assert.equal(res.status, 0, res.error?.message || res.stderr.slice(-400))
    assert.equal(res.stdout.match(/<title>(.*?)<\/title>/)?.[1], 'OK')
    const raw = res.stdout.match(/<pre id="report">([\s\S]*?)<\/pre>/)?.[1]
    assert.ok(raw, '未输出布局测量结果')
    const report = JSON.parse(raw)

    // 主流桌面宽度（>= 960px）：必须单行展示全部 4 个额度窗口，不能折成两行或裁剪上下文/刷新按钮。
    for (const row of report.standard) {
      assert.equal(row.overflow, false, `${row.width}px 发生水平溢出`)
      assert.equal(row.gitVisible, true, `${row.width}px 分支入口不可见`)
      assert.equal(row.ctxVisible, true, `${row.width}px 上下文胶囊被裁剪`)
      assert.equal(row.refreshVisible, true, `${row.width}px 刷新按钮越界`)
      assert.equal(row.pillCount, 4)
      if (row.width >= 960) {
        assert.equal(row.sameRow, true, `${row.width}px 应保持单行，实际 barH=${row.barH}`)
        assert.ok(row.barH <= 36, `${row.width}px 单行高度异常：${row.barH}`)
      }
      if (row.width >= 1536) {
        assert.equal(row.visibleTimes, 3, `${row.width}px 应保留倒计时`)
      }
      if (row.width === 860 || row.width === 720) {
        assert.equal(row.sameRow, false, `${row.width}px 窄窗应折到第二行`)
        assert.equal(row.pillRows, 1, `${row.width}px 第二行四枚胶囊应排成一行`)
        assert.ok(row.barH <= 68, `${row.width}px 高度过高：${row.barH}`)
      }
      if (row.width === 540) {
        assert.equal(row.pillRows, 2, `540px 应切为 2x2 网格而非单列堆叠，实际行数=${row.pillRows}`)
        assert.ok(row.barH <= 96, `540px 高度过高：${row.barH}`)
      }
    }

    // 大字号与全倒计时极限场景：主流宽度依旧单行且不溢出、不裁剪上下文。
    for (const row of [...report.large, ...report.allCountdownLarge]) {
      assert.equal(row.overflow, false, `大字号 ${row.width}px 溢出`)
      assert.equal(row.gitVisible, true, `大字号 ${row.width}px 分支入口不可见`)
      assert.equal(row.ctxVisible, true, `大字号 ${row.width}px 上下文被裁剪`)
      assert.equal(row.refreshVisible, true, `大字号 ${row.width}px 刷新按钮越界`)
      if (row.width >= 960) {
        assert.equal(row.sameRow, true, `大字号 ${row.width}px 应保持单行，实际 barH=${row.barH}`)
      }
    }

    // 超长分支名：分支自动省略号截断，不挤掉上下文胶囊且保持单行。
    for (const row of report.longBranch) {
      assert.equal(row.sameRow, true, `长分支 ${row.width}px 应保持单行`)
      assert.equal(row.ctxVisible, true, `长分支 ${row.width}px 上下文被裁剪`)
      assert.equal(row.gitVisible, true, `长分支 ${row.width}px 分支入口不可见`)
      assert.equal(row.overflow, false, `长分支 ${row.width}px 溢出`)
    }

    // Codex 两窗口保持单行。
    for (const row of report.codex) {
      assert.equal(row.sameRow, true, `Codex ${row.width}px 应保持单行`)
      assert.equal(row.overflow, false, `Codex ${row.width}px 溢出`)
    }
  } finally {
    // Windows 上浏览器退出后配置目录仍可能短暂占用。
    fs.rmSync(dir, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 })
  }
})
