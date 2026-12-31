// 纯前端安全渲染工具：Markdown 渲染与 ANSI 终端日志着色，严格转义 HTML 防 XSS。
import { renderToString } from 'katex'
import { escapeHtml } from './escapeHtml'
export { escapeHtml }
export * from './logFormat'

// 文件夹统一使用琥珀色，文件按名称和扩展名选择图标配色。
export function fileIconTone(name: string, isDir: boolean): string {
  const key = name.toLowerCase()
  if (isDir) return 'amber'
  if (/^(package(-lock)?\.json|\.git.*|yarn\.lock|pnpm-lock\.yaml)$/.test(key)) return 'red'
  if (/^(vite|webpack|rollup|vitest)\.config\.|^\.env(\.|$)/.test(key)) return 'purple'
  if (/^(license|copying)(\.|$)/.test(key)) return 'amber'
  if (/(_test\.go|\.(test|spec)\.[cm]?[jt]sx?)$/.test(key)) return 'green'
  if (/(\.go|^go\.(mod|sum|work))$/.test(key)) return 'cyan'
  if (/\.(md|mdx)$/.test(key)) return 'purple'
  if (/\.(vue|sh|bash|sql)$/.test(key)) return 'green'
  if (/\.(js|jsx|mjs|cjs|json|jsonc|yaml|yml|toml)$/.test(key)) return 'amber'
  if (/\.(ts|tsx|mts|cts|py|ps1|c|cpp|h)$/.test(key)) return 'blue'
  if (/\.(html?|xml|java|rs|svelte)$/.test(key)) return 'red'
  if (/\.(css|scss|sass|less|cs|php)$/.test(key)) return 'purple'
  if (/\.(svg|png|jpe?g|gif|webp|ico|avif)$/.test(key)) return 'pink'
  return 'slate'
}

// 仅解码本机盘符 URI，避免 URL 规范化吞掉越界路径段。
function localFilePath(value: string): string {
  const match = /^file:\/\/(?:localhost)?\/([a-z]:\/[^?#]+)$/i.exec(value.replace(/&#39;/g, "'"))
  if (!match) return ''
  try {
    const path = decodeURIComponent(match[1].replace(/&amp;/g, '&'))
    const parts = path.slice(3).split('/')
    if (parts.some(part => !part || /[ .]$|[\\:*?"<>|\x00-\x1f]/.test(part))) return ''
    return escapeHtml(path)
  } catch {
    return ''
  }
}

// 预览只定位到首行，行列后缀不参与路径解析和复制。
function fileLineAttribute(location: string): string {
  const line = Number(location.match(/^(?:#L|:)(\d+)/i)?.[1])
  return Number.isSafeInteger(line) && line > 0 ? ` data-file-line="${line}"` : ''
}

// 输入已转义，只将完整的盘符文件路径缩写为文件名，保留原路径供打开与复制。
function localFileButton(value: string, label = '', location = ''): string {
  const path = value.replace(/\\/g, '/')
  if (!/^[a-z]:\//i.test(path) || /[\x00-\x1f:*?"<>|]|&(?:lt|gt|quot);/.test(path.slice(3))) return ''
  const parts = path.slice(3).split('/')
  if (parts.some(part => !part || /[ .]$/.test(part))) return ''
  const name = parts[parts.length - 1]
  if (!label && !/\.[\p{L}\d_-]+$/u.test(name)) return ''
  return `<button type="button" class="projectLink" data-local-file="${path}"${fileLineAttribute(location)} title="${path.replace(/\//g, '\\')}">${label || name + location}</button>`
}

// 仅识别常见文件扩展名，避免将版本号、网址和普通代码变成项目链接。
export function previewableChatFile(path: string): boolean {
  return /\.(md|markdown|txt|log|go|mod|sum|tsx?|jsx?|[cm]js|vue|css|scss|html?|jsonc?|ya?ml|toml|xml|ini|sql|py|java|rs|c|cpp|h|cs|ps1|sh|bat|cmd)$/i.test(path)
}

// 分离源码行列号，兼容 Windows 盘符前多出的斜杠。
function chatFileTarget(value: string) {
  const location = value.match(/(?:#L[1-9]\d*(?:C\d+)?(?:-L?\d+(?:C\d+)?)?|:[1-9]\d*(?::\d+|-\d+)?)$/i)?.[0] || ''
  const path = value.slice(0, value.length - location.length).replace(/^\/(?=[a-z]:[\\/])/i, '')
  return { path, location }
}

// 项目链接保留原文中的行列号，悬停只显示文件路径。
function chatFileButton(value: string): string {
  const { path: target, location } = chatFileTarget(value)
  if (/^file:/i.test(target)) return localFileButton(localFilePath(target), '', location)
  if (/^[a-z]:[\\/]/i.test(target)) return localFileButton(target, '', location)
  const path = target.replace(/\\/g, '/').replace(/^\.\//, '')
  if (!/^[\p{L}\d_.-]+(?:\/[\p{L}\d_.-]+)*$/u.test(path) || path.split('/').some(part => /[.]$/.test(part))) return ''
  if (!previewableChatFile(path) && !/\.(exe|msi|apk|pdf|docx?|xlsx?|pptx?|odt|ods|odp|rtf|csv|tsv|epub|png|jpe?g|gif|webp|svg|bmp|ico|heic|avif|tiff?|zip|7z|rar|tar|gz|tgz|bz2|xz|zst|mp3|wav|flac|ogg|aac|m4a|mp4|mov|mkv|webm|avi|srt|vtt|bin|db|sqlite3?|patch|diff|jsonl|ipynb)$/i.test(path)) return ''
  return `<button type="button" class="projectLink" data-project-file="${path}"${fileLineAttribute(location)} title="${path}">${value}</button>`
}

// 路径筛选兼容从 Windows 复制的相对路径，文件请求仍使用清单原值。
export function pathSearchTerm(query: string) {
  return query.trim().replace(/\\/g, '/').replace(/^\.\//, '').toLowerCase()
}

// 让完整统计与紧凑的增删行数共用数字格式和颜色。
function lineChanges(added?: string, removed?: string): string {
  const count = (n: string) => n.replace(/\B(?=(\d{3})+(?!\d))/g, ',')
  return [
    added && `<span class="mdPositive">+${count(added)}</span>`,
    removed && `<span class="mdNegative">−${count(removed)}</span>`,
  ].filter(Boolean).join(' ')
}

// 仅美化完整的 Git 短统计，保留原文供悬停核对。
function changeSummary(value: string): string {
  const pair = /^\+(\d{1,12})\s*(?:\/|,|，|\s)\s*[-−](\d{1,12})$/.exec(value)
  if (pair) return `<span class="mdStats" title="${value}">${lineChanges(pair[1], pair[2])}</span>`
  const match = /^(\d+) files? changed(?:, (\d+) insertions?\(\+\))?(?:, (\d+) deletions?\(-\))?$/.exec(value)
  if (!match) return ''
  const count = (n: string) => n.replace(/\B(?=(\d{3})+(?!\d))/g, ',')
  return `<span class="mdStats" title="${value}">${count(match[1])} 个文件 ${lineChanges(match[2], match[3])}</span>`
}

// 拆分推送摘要，同名分支只展示远端全名，悬停仍可核对原文。
function pushSummary(value: string): string {
  const match = /^([a-f\d]{7,40}\.{2,3}[a-f\d]{7,40})\s+([^\s]+)\s+(?:→|-&gt;)\s+([^\s]+)$/i.exec(value)
  if (!match) return ''
  const [, range, local, remote] = match
  const same = remote === local || remote.slice(remote.indexOf('/') + 1) === local
  const from = same ? '' : `<span>${local}</span> `
  return `<span class="mdPush" title="${value}"><span class="mdRange">${range}</span> ${from}<span class="mdTarget">→ ${remote}</span></span>`
}

// GitHub 标志随文字缩放，离线渲染无需请求外部图片。
const githubMark = '<svg class="githubMark" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M12 .297c-6.63 0-12 5.373-12 12 0 5.303 3.438 9.8 8.205 11.385.6.113.82-.258.82-.577 0-.285-.01-1.04-.015-2.04-3.338.724-4.042-1.61-4.042-1.61-.546-1.385-1.335-1.754-1.335-1.754-1.087-.744.084-.729.084-.729 1.205.084 1.838 1.236 1.838 1.236 1.07 1.835 2.809 1.305 3.495.998.108-.776.417-1.305.76-1.605-2.665-.3-5.466-1.332-5.466-5.93 0-1.31.465-2.38 1.235-3.22-.135-.303-.54-1.523.105-3.176 0 0 1.005-.322 3.3 1.23.96-.267 1.98-.399 3-.405 1.02.006 2.04.138 3 .405 2.28-1.552 3.285-1.23 3.285-1.23.645 1.653.24 2.873.12 3.176.765.84 1.23 1.91 1.23 3.22 0 4.61-2.805 5.625-5.475 5.92.42.36.81 1.096.81 2.22 0 1.606-.015 2.896-.015 3.286 0 .315.21.69.825.57C20.565 22.092 24 17.592 24 12.297c0-6.627-5.373-12-12-12"/></svg>'

// 仓库地址显示为所有者和仓库名，保留自定义链接文案与原始克隆地址。
function webLink(url: string, label = url): string {
  const repo = /^(https?:\/\/(?:github\.com|gitlab\.com|gitee\.com|bitbucket\.org)\/)([\w-][\w.-]*\/[\w-][\w.-]*?)(?:\.git)?\/?$/i.exec(url)
  if (repo && label === url) {
    const icon = /^https?:\/\/github\.com\//i.test(url) ? githubMark : ''
    return `<a href="${repo[1]}${repo[2]}" title="${url}" target="_blank" rel="noopener noreferrer">${icon}${repo[2]}</a>`
  }
  return `<a href="${url}" target="_blank" rel="noopener noreferrer">${label}</a>`
}

// 固定路径的线性图标不接收消息中的 SVG 内容。
const summaryIcons = {
  Positive: 'M3 8l3.5 3.5L13 4.5',
  Negative: 'M4 4l8 8M12 4l-8 8',
  Caution: 'M8 2L1.5 14h13L8 2ZM8 6v3m0 2.5v.1',
  branch: 'M4 2v9m0 0a2 2 0 1 0 0 4 2 2 0 1 0 0-4Zm0 0c0-4 8 0 8-6m0 0a2 2 0 1 0 0-4 2 2 0 1 0 0 4Z',
  file: 'M3 1.5h6L13 6v8.5H3ZM9 2v4h4M6 9h4m-4 2.5h3',
  server: 'M2 2h12v5H2ZM2 9h12v5H2ZM5 4.5h.1M5 11.5h.1',
  version: 'M2 2h6l6 6-6 6-6-6ZM5.5 5.5h.1',
}

// 图标仅作装饰，复制和朗读仍以文字为准。
function summaryIcon(kind: keyof typeof summaryIcons): string {
  return `<svg class="mdSymbol" viewBox="0 0 16 16" aria-hidden="true"><path d="${summaryIcons[kind]}"/></svg>`
}

// 仅转换完整的技术标识，不拆分命令、参数或源代码。
function technicalValue(value: string): string {
  const commit = /^(feat|fix|docs|style|refactor|perf|test|build|ci|chore|revert)(\([\w./-]+\))?(!?):\s+(.+)$/i.exec(value)
  if (commit) return `<span class="mdKind">${commit[1]}${commit[2] || ''}${commit[3]}</span> ${commit[4]}`
  if (/^v?\d+\.\d+\.\d+(?:-[\w.-]+)?(?:\+[\w.-]+)?$/i.test(value)) {
    return `<span class="mdValue">${summaryIcon('version')}${value}</span>`
  }
  const address = /^(localhost|127\.0\.0\.1|\[::1\]):([1-9]\d{0,4})(\/[^\s]*)?$/i.exec(value)
  if (address && Number(address[2]) <= 65535) return `<span class="mdValue">${summaryIcon('server')}${value}</span>`
  return ''
}

// 只在行首、独立状态及明确的字段中识别摘要，跳过已经保护的链接和代码。
function summaryFields(text: string, codes: Map<string, string>, stash: (html: string) => string): string {
  text = text.replace(/^((?:\*\*)?(?:已)?(?:新增|修改|删除|更新|生成)?文件(?:\*\*)?[：:](?:\*\*)?\s*)(?=\S)/,
    (_, prefix) => prefix + stash(summaryIcon('file')))
  text = text.replace(/^((?:\*\*)?(?:测试(?:结果)?|用例)(?:\*\*)?[：:](?:\*\*)?\s*)((?:\d+\s*(?:[项个]\s*)?(?:通过|失败|跳过|passed|failed|skipped)[，,、\s]*)+)$/i,
    (_, prefix, counts: string) => prefix + counts.replace(/(\d+)\s*(?:[项个]\s*)?(通过|失败|跳过|passed|failed|skipped)/gi,
      (value, n, status) => {
        const tone = Number(n) === 0 ? 'Aside' : /失败|failed/i.test(status) ? 'Negative' : /跳过|skipped/i.test(status) ? 'Caution' : 'Positive'
        return stash(`<span class="md${tone}">${value}</span>`)
      }))
  text = text.replace(/^((?:\*\*)?(?:当前)?分支(?:\*\*)?[：:](?:\*\*)?\s*)(\x00T\d+\x00)(?:\s*[（(]跟踪\s*(\x00T\d+\x00)[）)])?/,
    (all, prefix, localToken, remoteToken) => {
      const local = codes.get(localToken)
      const remote = codes.get(remoteToken)
      if (!local || !/^[\w./-]+$/.test(local) || (remoteToken && !remote)) return all
      const title = remote ? `${local} → ${remote}` : local
      const same = remote && remote.includes('/') && remote.slice(remote.indexOf('/') + 1) === local
      const label = remote && !same ? title : local
      return prefix + stash(`<span class="mdValue" title="${title}">${summaryIcon('branch')}${label}</span>`)
    })
  text = text.replace(/^((?:\*\*)?(?:版本号?|地址|端口|服务地址|访问地址)(?:\*\*)?[：:](?:\*\*)?\s*)(\S+)$/,
    (all, prefix, token) => {
      const value = codes.get(token) ?? token
      const port = prefix.includes('端口') && /^[1-9]\d{0,4}$/.test(value) && Number(value) <= 65535
      const html = port ? `<span class="mdValue">${summaryIcon('server')}${value}</span>` : technicalValue(value)
      return html ? prefix + stash(html) : all
    })
  text = text.replace(/^((?:\*\*)?(?:(?:测试|构建|编译|验证|服务|部署|状态)(?:\*\*)?[：:](?:\*\*)?\s*(?:\*\*)?)?)(已全部暂存完成|已提交并推送(?:到远端)?|已完成|已启动|服务启动成功|服务启动失败|(?:测试|构建|编译|验证|部署)?(?:已通过|通过|成功|失败)|错误|警告|注意|待确认|已跳过|跳过|pass|passed|fail|failed|error|warning|skipped)(?=(?:\*\*)?(?:[：:]|[。！!]?(?:\*\*)?$))/i,
    (_, prefix, label) => {
      const tone = /失败|错误|fail|error/i.test(label) ? 'Negative'
        : /警告|注意|待确认|跳过|warning|skipped/i.test(label) ? 'Caution' : 'Positive'
      return prefix + stash(`<span class="md${tone}">${summaryIcon(tone)}${label}</span>`)
    })
  return text.replace(/（(?:含|共|其中|修改|新增|删除|耗时)[^（）*\x00]{0,60}）/g,
    note => /\d/.test(note) ? stash(`<span class="mdAside">${note}</span>`) : note)
}

// 区分按键、数值、界面文案和源码，长代码允许自然换行。
function inlineValue(value: string): string {
  if (/^[a-z]:[\\/][^:*?"<>|\r\n]*$/i.test(value)) return `<span class="mdValue">${value}</span>`
  const shortcut = /^(.*?)(\b(?:(?:Ctrl|Alt|Shift|Cmd|Win|Meta)\+)+(?:[A-Z0-9]|F\d{1,2}|Enter|Space|Tab|Esc|Delete|Backspace|Home|End|Up|Down|Left|Right))$/i.exec(value)
  if (shortcut && (!shortcut[1] || /^[\p{L} ]+\s$/u.test(shortcut[1]))) {
    return `${shortcut[1]}<kbd class="kbd">${shortcut[2]}</kbd>`
  }
  if (/^\d+(?:\.\d+)?(?:px|rem|em|vh|vw|ms|s|%|MiB|MB|GB)(?:\s*[-–—~至]\s*\d+(?:\.\d+)?(?:px|rem|em|vh|vw|ms|s|%|MiB|MB|GB))?$/.test(value)
      || /^\d+\s*\/\s*\d+$/.test(value)) return `<span class="mdMeasure">${value}</span>`
  if (/^[\p{Script=Han} ✓✔]+$/u.test(value) || (value.includes(' / ') && value.split(' / ').every(part => /^[\p{L}✓✔ ]+$/u.test(part)))) {
    return `<span class="mdLabel">${value}</span>`
  }
  const kind = value.length > 24 || /^\.[\w-]+(?:::[\w-]+)?$/.test(value) ? 'mdSnippet' : 'inlineCode'
  return `<code class="${kind}">${value}</code>`
}

// 仅处理正文与强调标签的边界。保留已有空格供复制，缺失时用空元素留白。
function spaceMixedText(text: string): string {
  if (!/\p{Script=Han}/u.test(text)) return text
  // 连续汉字或连续字母数字内部无需逐字进入替换回调。
  return text.replace(/(\p{Script=Han}(?!\p{Script=Han})|[a-zA-Z0-9](?![a-zA-Z0-9]))((?:<\/(?:strong|em|del)>)*)( *)(?=((?:<(?:strong|em|del)>)*)([\p{Script=Han}a-zA-Z0-9]))/gu,
    (match, left, close, spaces, open, right) => {
      const han = /\p{Script=Han}/u
      if (han.test(left) !== han.test(right)) return left + close + `<span class="mdGap">${spaces}</span>`
      if (spaces && (close || open) && han.test(left)) return left + close + `<span class="mdJoin">${spaces}</span>`
      return match
    })
}

// 将行内 Markdown（代码、粗体、斜体、删除线、安全链接）转换为受控 HTML。
function workspaceLabel(path: string) {
  return '<span class="mdValue" title="' + path + '">对话目录</span>'
}

function mathMarkup(tex: string, displayMode: boolean): string {
  if (!tex.trim() || tex.length > 8192) return ''
  try {
    const math = renderToString(tex.trim(), {
      output: 'mathml', displayMode, trust: false, strict: 'error', maxExpand: 500, maxSize: 12,
    })
    return displayMode ? '<span class="mdMathBlock">' + math + '</span>' : math
  } catch {
    return ''
  }
}

function inlineMarkdown(raw: string, session: number): string {
  const tokens: string[] = []
  const stash = (html: string) => {
    const id = `\x00T${tokens.length}\x00`
    tokens.push(html)
    return id
  }
  // 在 HTML 转义前解析原始 TeX，跳过代码和转义符，单美元符号内侧不能有空格。
  let source = raw.replace(/\x00/g, '')
  if (/[\\$]/.test(source)) {
    source = source.replace(/`[^`\n]+`|\\[\\$]|\\\[([^`\n]*?)\\\]|\\\(([^`\n]*?)\\\)|\$\$([^`\n]*?)\$\$|(?<!\$)\$(?![\s$])([^`$\n]+?)(?<!\s)\$(?![\d$])/g,
      (match, block, inline, dollars, short) => {
        const tex = block ?? inline ?? dollars ?? short
        if (tex == null) return match
        return stash(mathMarkup(tex, block != null || dollars != null) || escapeHtml(match))
      })
  }
  let text = escapeHtml(source)
  // 先保护行内代码，避免内部符号被二次格式化。
  const codeLabels = new Map<string, string>()
  text = text.replace(/`([^`\n]+)`/g, (_, code: string) => {
    const url = /^https?:\/\/[^\s<>]+$/i.test(code) ? webLink(code) : ''
    const workspace = /^[a-z]:[\\/].*?[\\/]Orvix[\\/]chat-workspaces[\\/]\d+[\\/]?$/i.test(code) ? workspaceLabel(code) : ''
    const token = stash(workspace || url || changeSummary(code) || pushSummary(code) || technicalValue(code) || chatFileButton(code) || inlineValue(code))
    codeLabels.set(token, code)
    return token
  })
  // 识别本地路径，保留代码和网络链接，图片只通过受控接口加载。
  text = text.replace(/!?\[([^\]\n]*)\]\(((?:[^()\n]|\([^()\n]*\))+)\)/g, (original, label: string, value: string) => {
    const { path: target, location } = chatFileTarget(value)
    label = label.replace(/\x00T\d+\x00/g, token => codeLabels.get(token) ?? '')
    const conversation = /^conversation:\/\/([a-f0-9]{8}-(?:[a-f0-9]{4}-){3}[a-f0-9]{12})$/i.exec(target)
    if (conversation && !original.startsWith('!')) {
      const id = conversation[1].toLowerCase()
      const caption = !label || label.toLowerCase() === id ? '查看过程' : label
      return stash('<button type="button" class="projectLink" data-conversation="' + id + '" title="子代理会话 ' + id + '">' + caption + '</button>')
    }
    const uri = /^file:/i.test(target)
    const path = uri ? localFilePath(target) : target.replace(/\\/g, '/').replace(/^\.\//, '')
    const relative = path.replace(/^[a-z]:\//i, '')
    if (!path || !uri && (/[:?#\x00]/.test(relative) || relative.split('/').some(part => !part || part === '.' || part === '..') || !relative.includes('.'))) return original
    const caption = label || relative.split('/').pop()
    const link = /^[a-z]:\//i.test(path) ? localFileButton(path, uri ? caption : label, location)
      : '<button type="button" class="projectLink" data-project-file="' + path + '"' + fileLineAttribute(location) + ' title="' + path + '">' + caption + '</button>'
    if (!link) return original
    if (!location && (!uri || session) && /\.(svg|png|jpe?g|gif|webp)$/i.test(path)) {
      return stash('<chat-image>' + link + '</chat-image>')
    }
    return stash(link)
  })
  // 仅允许 http/https 链接，避免 javascript: 等协议注入。
  text = text.replace(/\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g, (_, label: string, url: string) =>
    stash(webLink(url, label.replace(/\x00T\d+\x00/g, token => codeLabels.get(token) ?? ''))),
  )
  // 先保护独立网址，避免路径、下划线或星号被当作 Markdown。
  text = text.replace(/(^|[\s（(：，。])(https?:\/\/(?:(?!&(?:lt|gt|quot|#39);)[^\s\x00，。；！？、（）()<>])+)/gi,
    (_, prefix, url: string) => {
      const target = url.replace(/[.,!?:;]+$/, '')
      return /^https?:\/\/[^/]/i.test(target) ? prefix + stash(webLink(target)) + url.slice(target.length) : prefix + url
    })
  text = text.replace(/\b\d+ files? changed(?:, \d+ insertions?\(\+\))?(?:, \d+ deletions?\(-\))?(?![\w])/g,
    value => stash(changeSummary(value)))
  text = summaryFields(text, codeLabels, stash)
  if (/改动|变更|增删|文件|代码行/.test(text)) {
    text = text.replace(/\+\d{1,12}\s*\/\s*[-−]\d{1,12}(?![\d.])/g, value => stash(changeSummary(value)))
  }
  // 只强调验证语境下的完整通过数，不把日期或任务进度误判为测试结果。
  if (/测试|验证|单测|用例/.test(text)) {
    text = text.replace(/[（(](\d+)\s*\/\s*(\d+)[）)]/g, (all, passed, total) =>
      passed === total && Number(total) > 0 ? stash(`<span class="mdPositive">${all}</span>`) : all)
  }
  text = text.replace(/(^|[\s（(：，。*])([a-z]:[\\/][^\s\x00，。；！？、（）()*<>|":]+?[\\/]Orvix[\\/]chat-workspaces[\\/]\d+[\\/]?)(?=$|[\s，。；！？、）)*,;])/gi,
    (_, prefix, path) => prefix + stash(workspaceLabel(path)))
  // 普通正文以空白或标点为界，含空格的路径可用行内代码包裹。
  text = text.replace(/(^|[\s（(：，。*])((?:(?:file:\/\/(?:localhost)?\/|\/)?[a-z]:[\\/])?[^\s\x00，。；！？、（）()*<>|":]+?\.[\w-]+(?:#L[\dCL-]+|:\d+(?:[:-]\d+)?)?)(?=$|[\s\x00，。；！？、）)*,;]|\.(?:\s|$))/gi,
    (all, prefix, path) => {
      const button = chatFileButton(path)
      return button ? prefix + stash(button) : all
    })
  return spaceMixedText(emphasis(text)).replace(/\x00T(\d+)\x00/g, (_, i: string) => tokens[Number(i)] ?? '')
}

function emphasis(text: string, plain = false) {
  text = text.replace(/\*\*([^*\n]+)\*\*/g, plain ? '$1' : '<strong>$1</strong>')
  // 双下划线仅在词边界强调，避免改写标识符。
  text = text.replace(/(?<![\p{L}\p{N}_])__(?!\s)([^_\n]+)(?<!\s)__(?![\p{L}\p{N}_])/gu, plain ? '$1' : '<strong>$1</strong>')
  text = text.replace(/~~([^~\n]+)~~/g, plain ? '$1' : '<del>$1</del>')
  return text.replace(/(^|[^\w])\*([^*\n]+)\*(?!\w)/g, plain ? '$1$2' : '$1<em>$2</em>')
}

// 复制时保留行内代码和链接地址，跳过界面上的路径缩写、自动间距和高亮。
function plainInline(raw: string) {
  const tokens: string[] = []
  const stash = (value: string) => '\x00' + (tokens.push(value) - 1) + '\x00'
  const text = raw.replace(/\x00/g, '').replace(/`([^`]+)`/g, (_, code) => stash(code))
    .replace(/!?\[([^\]]*)\]\(((?:[^()]|\([^()]*\))+)\)/g, (_, label, url) =>
      !label || label === url ? stash(url) : label + ' (' + stash(url) + ')')
    .replace(/https?:\/\/[^\s\x00]+/g, stash)
  return emphasis(text, true).replace(/\x00(\d+)\x00/g, (_, i) => tokens[Number(i)])
}

export function markdownText(source: string) {
  return markdownBlocks(source, 0, undefined, false, 0, undefined, 'text').join('\n')
}

function isTableRow(line: string): boolean {
  const t = line.trim()
  return t.includes('|') && /^\|?.+\|.+\|?$/.test(t)
}

function isTableSep(line: string): boolean {
  const t = line.trim().replace(/^\|/, '').replace(/\|$/, '')
  const cells = t.split('|').map(c => c.trim())
  return cells.length >= 2 && cells.every(c => /^:?-{2,}:?$/.test(c))
}

// 单元格内的行内代码和转义竖线不参与分列。
function splitTableCells(line: string): string[] {
  const cells = ['']
  const row = line.trim().replace(/^\|/, '').replace(/(?<!\\)\|$/, '')
  for (const [part] of row.matchAll(/`[^`]*`|\\\||\||[^`\\|]+|./g)) {
    if (part === '|') cells.push('')
    else cells[cells.length - 1] += part === '\\|' ? '|' : part
  }
  return cells.map(cell => cell.trim())
}

const CODE_KEYWORDS = new Set([
  'as', 'async', 'await', 'bool', 'boolean', 'break', 'byte', 'case', 'catch', 'chan', 'char', 'class',
  'const', 'continue', 'def', 'default', 'defer', 'delete', 'do', 'double', 'elif', 'else', 'enum', 'export',
  'extends', 'fallthrough', 'false', 'final', 'finally', 'float', 'float32', 'float64', 'for', 'from', 'func',
  'function', 'go', 'goto', 'if', 'implements', 'import', 'in', 'int', 'int32', 'int64', 'interface', 'is',
  'lambda', 'let', 'long', 'make', 'map', 'new', 'nil', 'None', 'null', 'number', 'object', 'package', 'pass',
  'private', 'protected', 'public', 'raise', 'range', 'readonly', 'return', 'select', 'self', 'static',
  'string', 'struct', 'super', 'switch', 'this', 'throw', 'throws', 'true', 'True', 'False', 'try', 'type',
  'typeof', 'uint', 'uint32', 'uint64', 'undefined', 'var', 'void', 'while', 'with', 'yield',
  'SELECT', 'FROM', 'WHERE', 'JOIN', 'LEFT', 'RIGHT', 'INNER', 'ON', 'GROUP', 'BY', 'ORDER', 'LIMIT',
  'INSERT', 'INTO', 'VALUES', 'UPDATE', 'SET', 'DELETE', 'CREATE', 'TABLE', 'INDEX', 'AND', 'OR', 'NOT',
])

const HIGHLIGHT_LANGS = new Set([
  'go', 'golang', 'ts', 'tsx', 'typescript', 'js', 'jsx', 'javascript', 'cjs', 'mjs',
  'json', 'java', 'py', 'python', 'sh', 'bash', 'shell', 'ps1', 'powershell', 'css', 'scss', 'sql', 'yaml', 'yml', 'diff', 'patch',
])

// 轻量安全语法高亮：单遍扫描源码并先转义 HTML，零外部依赖。
export function highlightCode(raw: string, lang: string): string {
  const norm = (lang || '').trim().toLowerCase()
  if (!raw || !HIGHLIGHT_LANGS.has(norm)) return escapeHtml(raw)
  if (norm === 'diff' || norm === 'patch') {
    return raw
      .split('\n')
      .map(line => {
        const esc = escapeHtml(line)
        if (line.startsWith('+') && !line.startsWith('+++')) return `<span class="tok-add">${esc}</span>`
        if (line.startsWith('-') && !line.startsWith('---')) return `<span class="tok-del">${esc}</span>`
        if (line.startsWith('@@')) return `<span class="tok-fn">${esc}</span>`
        return esc
      })
      .join('\n')
  }
  const hashComment = norm === 'py' || norm === 'python' || norm === 'sh' || norm === 'bash' || norm === 'shell' || norm === 'ps1' || norm === 'powershell' || norm === 'yaml' || norm === 'yml'
  const sqlComment = norm === 'sql'
  const tokenRe = hashComment
    ? /(#[^\n]*|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|`(?:\\.|[^`\\])*`|\b0x[0-9a-fA-F]+\b|\b\d+(?:\.\d+)?\b|\b[A-Za-z_][A-Za-z0-9_]*\b)/g
    : sqlComment
      ? /(--[^\n]*|\/\*[\s\S]*?\*\/|'(?:''|[^'])*'|"(?:\\.|[^"\\\n])*"|\b\d+(?:\.\d+)?\b|\b[A-Za-z_][A-Za-z0-9_]*\b)/g
      : /(\/\/[^\n]*|\/\*[\s\S]*?\*\/|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|`(?:\\.|[^`\\])*`|\b0x[0-9a-fA-F]+\b|\b\d+(?:\.\d+)?\b|\b[A-Za-z_][A-Za-z0-9_]*\b)/g
  let out = ''
  let last = 0
  let m: RegExpExecArray | null
  while ((m = tokenRe.exec(raw)) !== null) {
    if (m.index > last) out += escapeHtml(raw.slice(last, m.index))
    const tok = m[0]
    const esc = escapeHtml(tok)
    if (tok.startsWith('//') || tok.startsWith('/*') || (hashComment && tok.startsWith('#')) || (sqlComment && tok.startsWith('--'))) {
      out += `<span class="tok-com">${esc}</span>`
    } else if (tok[0] === '"' || tok[0] === "'" || tok[0] === '`') {
      if (norm === 'json') {
        let k = tokenRe.lastIndex
        while (k < raw.length && (raw.charCodeAt(k) === 32 || raw.charCodeAt(k) === 9 || raw.charCodeAt(k) === 10 || raw.charCodeAt(k) === 13)) k++
        if (raw[k] === ':') {
          out += `<span class="tok-prop">${esc}</span>`
        } else {
          out += `<span class="tok-str">${esc}</span>`
        }
      } else {
        out += `<span class="tok-str">${esc}</span>`
      }
    } else if (/^\d/.test(tok)) {
      out += `<span class="tok-num">${esc}</span>`
    } else if (CODE_KEYWORDS.has(tok) || (sqlComment && CODE_KEYWORDS.has(tok.toUpperCase()))) {
      out += `<span class="tok-kw">${esc}</span>`
    } else if (/^[A-Z][A-Za-z0-9_]*$/.test(tok)) {
      out += `<span class="tok-type">${esc}</span>`
    } else if (raw[tokenRe.lastIndex] === '(') {
      out += `<span class="tok-fn">${esc}</span>`
    } else {
      out += esc
    }
    last = tokenRe.lastIndex
  }
  if (last < raw.length) out += escapeHtml(raw.slice(last))
  return out
}

// 仅在回复明确给出唯一 GitHub 仓库时关联提交，忽略代码块里的示例地址。
function linkCommits(blocks: string[], source: string): string[] {
  if (!/github\.com\//i.test(source) || !/提交|commit|\.\./i.test(source)) return blocks
  const repos = new Set<string>()
  for (const block of blocks) {
    for (const match of block.matchAll(/<a href="(https:\/\/github\.com\/[\w-]+\/[\w.-]+)(?=[/"?#])/gi)) {
      repos.add(match[1].replace(/\.git$/i, '').toLowerCase())
    }
  }
  if (repos.size !== 1) return blocks
  const [repo] = repos
  return blocks.map(block => block
    .replace(/<span class="mdRange">([a-f\d]{7,40}\.{2,3}[a-f\d]{7,40})<\/span>/gi,
      (_, range) => `<a class="mdRange" href="${repo}/compare/${range}" target="_blank" rel="noopener noreferrer">${range}</a>`)
    .replace(/((?:提交(?:哈希|记录| ID)?|commit)(?:<\/strong>)?[：:](?:<\/strong>)?\s*)<code class="inlineCode">([a-f\d]{7,40})<\/code>/gi,
    (_, label, hash) => `${label}<a class="mono" href="${repo}/commit/${hash}" target="_blank" rel="noopener noreferrer">${hash}</a>`))
}

// 在完整回复中按文件去重，流式缓存保留原始链接，避免重绘时丢图。
function renderChatImages(blocks: string[], session: number): string[] {
  const seen = new Set<string>()
  const marker = /<chat-image>(<button [^>]*data-(?:local|project)-file="([^"]+)"[^>]*>([^<]*)<\/button>)<\/chat-image>/g
  return blocks.map(block => {
    if (!block.includes('<chat-image>')) return block
    const onlyImages = /^<p class="mdP">(?:\s|·|<br>)*<\/p>$/.test(block.replace(marker, ''))
    const previews: string[] = []
    const body = block.replace(marker, (_, link: string, path: string, caption: string) => {
      const key = path.toLowerCase()
      const imageLink = link.replace('<button ', `<button data-image-link="${path}" `)
      if (seen.has(key)) return imageLink
      seen.add(key)
      const encoded = encodeURIComponent(path.replace(/&#39;/g, "'").replace(/&amp;/g, '&'))
      const src = `/api/chat-preview?session=${session}&amp;path=${encoded}`
      const image = `<button type="button" class="chatPreview" title="点击放大"><img loading="lazy" decoding="async" src="${src}" alt="${caption}" data-image-path="${path}"></button>`
      previews.push(onlyImages ? `<span class="chatFigure">${image}${imageLink}</span>` : image)
      return imageLink
    })
    if (!previews.length) return body
    const gallery = previews.length > 1 ? ' mdGallery' : ''
    return (onlyImages ? '' : body) + `<p class="mdP${gallery}">${previews.join('')}</p>`
  })
}

// 轻量安全的 Markdown 渲染器，兼容流式未闭合代码块、语法高亮与长代码块折叠。
export function renderMarkdown(source: string, session = 0, allowRun = false): string {
  return renderChatImages(linkCommits(markdownBlocks(source, session, undefined, allowRun), source), session).join('')
}

// PowerShell 可整段解析，其他终端仍限单行。折叠内容不提供执行入口。
function commandButton(lang: string, code: string, session: number): string {
  if (/[\x00-\x09\x0b-\x1f\x7f-\x9f\u200b-\u200f\u2028-\u202e\u2066-\u2069\ufeff]/.test(code)) return ''
  const kind = lang.toLowerCase()
  const shell = /^(powershell|pwsh|ps1)$/.test(kind) ? 'powershell'
    : /^(cmd|bat|batch)$/.test(kind) ? 'cmd'
    : /^(bash|sh|gitbash|git-bash)$/.test(kind) ? 'gitbash'
    : kind === 'shell' ? 'default' : ''
  if (!shell || (shell !== 'powershell' && code.includes('\n'))) return ''
  const lines = code.split('\n')
  if (lines.length > previewLines || !lines.some(line => line.trim() && !line.trimStart().startsWith('#')) ||
      lines.some(line => /^(?:::|rem(?:\s|$)|\$\s|PS [^>]*>|[a-z]:\\[^>]*>)/i.test(line.trim()))) return ''
  const attrs = `type="button" class="codeRunBtn" data-shell="${shell}" data-session="${session}"`
  const admin = shell === 'powershell' ? `<button ${attrs} data-admin="1" title="在独立的管理员 PowerShell 窗口运行">管理员运行</button>` : ''
  return `<button ${attrs} title="在当前项目终端执行">▶ 执行</button>` + admin
}

export type StreamList = {
  html: string; tag: 'ul' | 'ol'; start?: number; width?: string
  items: { body: string; className?: string }[]
}
export type StreamCode = { raw: string; lang: string; lines: number; preview: string }
const previewLines = 18

// 静态消息只在展开时高亮全文，复制始终使用原文。
export function toggleCodeBlock(button: HTMLElement, collapseLabel = '收起代码') {
  const block = button.closest('.codeBlock')
  const code = block?.querySelector('pre code')
  const raw = block?.querySelector<HTMLElement>('.codeCopyBtn')?.dataset.copyCode
  if (!block || !code || raw == null) return
  const collapsed = block.classList.toggle('isCollapsed')
  const text = collapsed ? raw.split('\n', previewLines).join('\n') : raw
  code.innerHTML = highlightCode(text, block.querySelector('.codeLang')?.textContent || '')
  button.textContent = collapsed ? `展开全部 (${button.dataset.toggleCode} 行)` : collapseLabel
}

// 每条流只复用解析器确认的完整块，切换会话或正文被替换时从头解析。
export function createMarkdownStream({ previewImages = true, codeBlocks, lists }: { previewImages?: boolean; codeBlocks?: Map<number,StreamCode>; lists?: Map<number,StreamList> } = {}) {
  let owner = 0
  let prefix = ''
  let stable: string[] = []
  let previous = new Map<string, string>()
  return (source: string, session: number) => {
    const text = source.replace(/\r\n?/g, '\n')
    if (owner !== session || !text.startsWith(prefix)) {
      owner = session
      prefix = ''
      stable = []
      previous.clear()
    }
    const boundary = { chars: 0, blocks: 0 }
    // 保留已提交块的原文，重新解析的尾部可能被改写成普通段落。
    if (codeBlocks) for (const index of codeBlocks.keys()) {
      if (index >= stable.length) codeBlocks.delete(index)
    }
    if (lists) for (const index of lists.keys()) {
      if (index >= stable.length) lists.delete(index)
    }
    // 列表、表格和软换行段落仍可能改变结构。只复用上一帧中原文相同的行内结果。
    const current = new Map<string, string>()
    const renderInline = (raw: string) => {
      const html = current.get(raw) ?? previous.get(raw) ?? inlineMarkdown(raw, session)
      current.set(raw, html)
      return html
    }
    const tail = markdownBlocks(text.slice(prefix.length), session, boundary, false, 0,
      codeBlocks && ((index, code) => codeBlocks.set(stable.length + index, code)), renderInline,
      lists && ((index, list) => lists.set(stable.length + index, list)))
    previous = current
    const result = stable.concat(tail)
    if (boundary.chars) {
      prefix = text.slice(0, prefix.length + boundary.chars)
      stable = result.slice(0, stable.length + boundary.blocks)
    }
    const blocks = linkCommits(result, text)
    return previewImages ? renderChatImages(blocks, session) : blocks.map(block => block.replace(/<\/?chat-image>/g, ''))
  }
}

// 只折叠纯文件枚举，包含原因、风险或其他正文时保持整段可见。
function fileDisclosure(html: string): string {
  if (!html.includes('class="projectLink"') || html.includes('data-conversation=')) return ''
  const start = html.indexOf('<button type="button" class="projectLink"')
  if (start < 0) return ''
  const label = html.slice(0, start).replace(/<\/?strong>|<svg class="mdSymbol"[^>]*>.*?<\/svg>/g, '').trim()
  if (label && !/^(?:[\u4e00-\u9fff]{0,10}文件(?:列表|清单)?|Files?)[：:]$/i.test(label)) return ''
  const files: string[] = []
  const other = html.slice(start).replace(/<button type="button" class="projectLink" [^>]*>[^<]*<\/button>/g, button => {
    files.push(button)
    return ''
  })
  if (files.length < 5 || !/^[\s、，,;；。·]*$/.test(other)) return ''
  const title = label ? label.slice(0, -1) : '文件'
  return `<details class="mdFiles"><summary>${title}（${files.length}）</summary><div>${files.join('')}</div></details>`
}

// 单一工作树的路径和分支可在详情中核对，摘要保留提交和工作树数量。
function worktreeDisclosure(raw: string, html: string): string {
  const match = /^(?:\*\*)?工作树列表(?:\*\*)?[：:](?:\*\*)?\s*仅\s*`[^`]+?\s+([\da-f]{7,40})\s+\[[^\]`]+\]`\s*[（(]无其他工作树[）)]$/i.exec(raw)
  return match ? `<details class="mdFiles"><summary>工作树（1） · ${match[1]}</summary>${html}</details>` : ''
}

// 只提交完整块，保留列表内部的空行以便后续说明和代码块继续归属当前项。
function markdownBlocks(source: string, session: number, boundary?: {chars:number; blocks:number}, allowRun = false, depth = 0,
  streamCode?: (index: number, code: StreamCode) => void,
  renderer: 'text' | ((raw: string) => string) = raw => inlineMarkdown(raw, session),
  streamList?: (index: number, list: StreamList) => void): string[] {
  const plain = renderer === 'text'
  const renderInline = plain ? plainInline : renderer
  // 普通段落按 Markdown 合并软换行，复制时保留原行界。
  function renderLines(lines: string[]) {
    let previousBreak = false
    return lines.map((line, index) => {
      const hard = index < lines.length - 1 && (line.endsWith('  ') || /(?:^|[^\\])(?:\\\\)*\\$/.test(line))
      const text = renderInline(hard ? line.replace(/ {2,}$|\\$/, '') : line)
      const separate = !line || text.includes('<chat-image>')
      const separator = plain ? '\n' : previousBreak || separate ? '<br>' : ' '
      previousBreak = hard || separate
      return index ? separator + text : text
    }).join('')
  }
  if (!source) return []
  const lines = source.replace(/\r\n?/g, '\n').split('\n')
  const out: string[] = []
  let i = 0
  let committed = 0

  while (i < lines.length) {
    const line = lines[i]
    const trimmed = line.trim()

    // 空行跳过。
    if (!trimmed) {
      if (plain) out.push('')
      i++
      if (boundary && i < lines.length) {
        while (committed < i) boundary.chars += lines[committed++].length + 1
        boundary.blocks = out.length
      }
      continue
    }

    // 多行公式不跨越空段或代码围栏，保持流式提交边界有效。
    if (trimmed === '\\[' || trimmed === '$$') {
      const close = trimmed === '$$' ? '$$' : '\\]'
      let end = i + 1
      while (end < lines.length && lines[end].trim() && !/^(`{3,}|~{3,})/.test(lines[end].trim()) && lines[end].trim() !== close) end++
      if (lines[end]?.trim() === close) {
        const tex = lines.slice(i + 1, end).join('\n')
        out.push(plain ? tex : '<p class="mdP">' + (mathMarkup(tex, true) || escapeHtml(lines.slice(i, end + 1).join('\n'))) + '</p>')
        i = end + 1
        continue
      }
    }

    // 围栏代码块（支持未闭合流式输出）。
    const fence = trimmed.match(/^(`{3,}|~{3,})\s*([a-zA-Z0-9_+#.-]*)\s*$/)
    if (fence) {
      const marker = fence[1][0]
      const minLen = fence[1].length
      const lang = fence[2] || ''
      const body: string[] = []
      let closed = false
      i++
      while (i < lines.length) {
        const close = lines[i].trim()
        if (close.length >= minLen && close.split('').every(ch => ch === marker)) {
          closed = true
          i++
          break
        }
        body.push(lines[i])
        i++
      }
      const rawCode = body.join('\n')
      if (plain) {
        out.push(rawCode)
        continue
      }
      const runBtn = allowRun && closed ? commandButton(lang, rawCode, session) : ''
      const lineCount = body.length
      const collapsible = lineCount > previewLines
      const preview = collapsible ? body.slice(0, previewLines).join('\n') : rawCode
      if (collapsible && streamCode) {
        streamCode(out.length, { raw: rawCode, lang, lines: lineCount, preview })
        out.push('')
        continue
      }
      const langTag = lang ? `<span class="codeLang">${escapeHtml(lang)}</span>` : '<span class="codeLang">code</span>'
      const toggleBtn = collapsible
        ? `<button type="button" class="codeToggleBtn" data-toggle-code="${lineCount}">展开全部 (${lineCount} 行)</button>`
        : ''
      out.push(
        `<div class="codeBlock${collapsible ? ' isCollapsed' : ''}"><div class="codeBar">${langTag}<div class="codeBarActs">${toggleBtn}${runBtn}<button type="button" class="codeCopyBtn" data-copy-code="${escapeHtml(rawCode)}">复制代码</button></div></div><pre><code>${highlightCode(preview, lang)}</code></pre></div>`,
      )
      continue
    }

    // 标题 h1-h6。
    const heading = trimmed.match(/^(#{1,6})\s+(.+)$/)
    if (heading) {
      const level = heading[1].length
      out.push(plain ? renderInline(heading[2]) : `<h${level} class="mdH${level}">${renderInline(heading[2])}</h${level}>`)
      i++
      continue
    }

    // 分割线。
    if (/^(-{3,}|\*{3,}|_{3,})$/.test(trimmed)) {
      if (!plain) out.push('<hr class="mdHr">')
      i++
      continue
    }

    // 表格。
    if (i + 1 < lines.length && isTableRow(line) && isTableSep(lines[i + 1])) {
      const headers = splitTableCells(line)
      const alignment = splitTableCells(lines[i + 1]).map(cell =>
        !cell.endsWith(':') ? '' : cell.startsWith(':') ? ' class="mdCenter"' : ' class="mdRight"')
      i += 2
      const rows: string[][] = []
      while (i < lines.length && lines[i].trim() && isTableRow(lines[i])) {
        rows.push(splitTableCells(lines[i]))
        i++
      }
      if (plain) {
        out.push([headers, ...rows].map(row => row.map(renderInline).join('\t')).join('\n'))
        continue
      }
      const thead = `<thead><tr>${headers.map((h, idx) => `<th${alignment[idx] || ''}>${renderInline(h)}</th>`).join('')}</tr></thead>`
      const tbody = `<tbody>${rows
        .map(r => `<tr>${headers.map((_, idx) => `<td${alignment[idx] || ''}>${renderInline(r[idx] ?? '')}</td>`).join('')}</tr>`)
        .join('')}</tbody>`
      const copyBtn = '<button type="button" class="tableCopyBtn iconBtn xs" title="复制表格" aria-label="复制表格"><svg viewBox="0 0 20 20" aria-hidden="true"><rect x="7" y="7" width="10" height="10" rx="2"/><path d="M4 13H3a1 1 0 0 1-1-1V4a2 2 0 0 1 2-2h8a1 1 0 0 1 1 1v1"/></svg></button>'
      out.push(`<div class="mdTableBlock"><div class="mdTableWrap"><table class="mdTable">${thead}${tbody}</table></div>${copyBtn}</div>`)
      continue
    }

    // 引用块。
    if (/^>\s?/.test(trimmed)) {
      const quoteLines: string[] = []
      while (i < lines.length && /^>\s?/.test(lines[i].trim())) {
        quoteLines.push(lines[i].trim().replace(/^>\s?/, ''))
        i++
      }
      out.push(plain ? renderLines(quoteLines) : `<blockquote class="mdQuote">${renderLines(quoteLines)}</blockquote>`)
      continue
    }

    // 三类列表共享缩进解析，子列表、段落和代码块留在所属条目中。
    const listMarker = /^(\s*)(?:(\d+)[.)]|[-*+])\s+/
    const first = line.match(listMarker)
    if (first) {
      const items: StreamList['items'] = []
      const tag = first[2] ? 'ol' : 'ul'
      const start = Number(first[2])
      const attr = start !== 1 && Number.isSafeInteger(start) ? ` start="${start}"` : ''
      while (i < lines.length) {
        const marker = lines[i].match(listMarker)
        if (!marker || marker[1] !== first[1] || !!marker[2] !== !!first[2]) break
        const content = lines[i++].slice(marker[0].length)
        const children: string[] = []
        let fenceMarker = ''
        while (i < lines.length) {
          const next = lines[i]
          // 围栏内的空行和未缩进代码都属于原代码块，避免误识别成列表或正文。
          if (fenceMarker) {
            const close = next.trim()
            if (close.length >= fenceMarker.length && close.split('').every(ch => ch === fenceMarker[0])) fenceMarker = ''
            children.push(next.slice(Math.min(next.length - next.trimStart().length, marker[0].length)))
            i++
            continue
          }
          if (!next.trim()) {
            if (children.length) children.push('')
            i++
            continue
          }
          const indent = next.length - next.trimStart().length
          if (depth >= 8 || indent <= marker[1].length) break
          fenceMarker = next.trim().match(/^(`{3,}|~{3,})\s*[a-zA-Z0-9_+#.-]*$/)?.[1] || ''
          children.push(next.slice(Math.min(indent, marker[0].length)))
          i++
        }
        const nested = children.length ? markdownBlocks(children.join('\n'), session, undefined, allowRun, depth + 1, undefined, renderer).join(plain ? '\n' : '') : ''
        if (plain) {
          const prefix = tag === 'ol' ? (start + items.length) + '. ' : '• '
          items.push({body: prefix + renderInline(content) + (nested ? '\n  ' + nested.replaceAll('\n', '\n  ') : '')})
          continue
        }
        const task = tag === 'ul' && content.match(/^\[([ xX])\]\s+(.+)$/)
        if (task) {
          const checked = task[1].toLowerCase() === 'x'
          items.push({className: checked ? 'mdTask done' : 'mdTask ', body: `<span class="mdBox">${checked ? '✓' : ''}</span><div><span class="mdTaskLabel">${renderInline(task[2])}</span>${nested}</div>`})
        } else {
          const html = renderInline(content)
          items.push({body: (fileDisclosure(html) || worktreeDisclosure(content, html) || html) + nested})
        }
      }
      if (plain) {
        out.push(items.map(item => item.body).join('\n'))
        continue
      }
      // 按最后一个编号预留标记宽度，跨越 9、99 等边界时仍对齐。
      const last = start + items.length - 1
      const width = Number.isSafeInteger(last) && last >= 10 ? `${String(last).length + 1.5}ch` : undefined
      const gutter = width ? ` style="--marker-width:${width}"` : ''
      const rows = items.map(item => item.className ? `<li class="${item.className}">${item.body}</li>` : `<li>${item.body}</li>`)
      const html = `<${tag} class="mdList"${attr}${gutter}>${rows.join('')}</${tag}>`
      streamList?.(out.length, { html, tag, start: attr ? start : undefined, width, items })
      out.push(html)
      continue
    }

    // 普通段落：合并相邻普通文本行。
    const para: string[] = []
    while (
      i < lines.length &&
      lines[i].trim() &&
      !/^(\\\[|\$\$)$/.test(lines[i].trim()) &&
      !/^(`{3,}|~{3,})/.test(lines[i].trim()) &&
      !/^#{1,6}\s+/.test(lines[i].trim()) &&
      !/^>\s?/.test(lines[i].trim()) &&
      !/^\s*[-*+]\s+/.test(lines[i]) &&
      !/^\s*\d+[.)]\s+/.test(lines[i]) &&
      !/^(-{3,}|\*{3,}|_{3,})$/.test(lines[i].trim()) &&
      !(i + 1 < lines.length && isTableRow(lines[i]) && isTableSep(lines[i + 1]))
    ) {
      para.push(lines[i])
      i++
    }
    // 不完整或不支持的围栏标记按普通文本消费，防止流式解析停在同一行。
    if (!para.length) para.push(lines[i++])
    const body = renderLines(para)
    out.push(plain ? body : fileDisclosure(body) || '<p class="mdP">' + body + '</p>')
  }

  return out
}

export type AgentMeta = {
  id: string
  name: string
  vendor: string
  short: string
  defaultModel: string
}

const AGENT_META_MAP: Record<string, AgentMeta> = {
  Codex: { id: 'Codex', name: 'Codex', vendor: 'OpenAI', short: 'Codex', defaultModel: '自动（Codex 默认）' },
  'Claude Code': { id: 'Claude Code', name: 'Claude Code', vendor: 'Anthropic', short: 'Claude', defaultModel: '自动（Claude 默认）' },
  Antigravity: { id: 'Antigravity', name: 'Antigravity', vendor: 'Google', short: 'Antigravity', defaultModel: '自动（Antigravity 默认）' },
}

// 固定内置品牌矢量图标（无动态拼接，安全可控）。
const AGENT_ICON_SVG: Record<string, string> = {
  Codex:
    '<svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M22.28 9.82a5.98 5.98 0 0 0-.52-4.91 6.05 6.05 0 0 0-6.51-2.9A6.07 6.07 0 0 0 4.98 4.18a5.98 5.98 0 0 0-4 2.9 6.05 6.05 0 0 0 .74 7.1 5.98 5.98 0 0 0 .51 4.91 6.05 6.05 0 0 0 6.51 2.9A5.98 5.98 0 0 0 13.26 24a6.06 6.06 0 0 0 5.77-4.21 5.99 5.99 0 0 0 4-2.9 6.06 6.06 0 0 0-.75-7.07zM13.26 22.43a4.48 4.48 0 0 1-2.88-1.04l.14-.08 4.78-2.76a.8.8 0 0 0 .39-.68v-6.74l2.02 1.17a.07.07 0 0 1 .04.05v5.58a4.5 4.5 0 0 1-4.49 4.5zM3.6 18.3a4.47 4.47 0 0 1-.54-3.01l.14.09 4.78 2.76a.77.77 0 0 0 .78 0l5.84-3.37v2.33a.08.08 0 0 1-.03.06L9.74 19.95a4.5 4.5 0 0 1-6.14-1.65zM2.34 7.9a4.49 4.49 0 0 1 2.37-1.97V11.6a.77.77 0 0 0 .39.68l5.81 3.35-2.02 1.17a.08.08 0 0 1-.07 0l-4.83-2.79A4.5 4.5 0 0 1 2.34 7.9zm16.6 3.86-5.83-3.39 2.02-1.16a.08.08 0 0 1 .07 0l4.83 2.79a4.49 4.49 0 0 1-.68 8.1v-5.67a.79.79 0 0 0-.41-.67zm2.01-3.02-.14-.09-4.77-2.78a.78.78 0 0 0-.79 0L9.41 9.23V6.9a.07.07 0 0 1 .03-.06l4.83-2.79a4.5 4.5 0 0 1 6.68 4.66zM8.31 12.86 6.29 11.7a.08.08 0 0 1-.04-.06V6.07a4.5 4.5 0 0 1 7.38-3.45l-.14.08-4.78 2.76a.8.8 0 0 0-.39.68zm1.1-2.37 2.6-1.5 2.6 1.5v3l-2.6 1.5-2.6-1.5z"/></svg>',
  'Claude Code':
    '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><g stroke="currentColor" stroke-width="2.1" stroke-linecap="round"><line x1="12" y1="2.4" x2="12" y2="21.6"/><line x1="2.4" y1="12" x2="21.6" y2="12"/><line x1="4.7" y1="5.6" x2="19.3" y2="18.4"/><line x1="19.3" y1="5.6" x2="4.7" y2="18.4"/><line x1="8.1" y1="3.3" x2="15.9" y2="20.7"/><line x1="15.9" y1="3.3" x2="8.1" y2="20.7"/></g><circle cx="12" cy="12" r="2.7" fill="currentColor"/></svg>',
  Antigravity:
    '<svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M10.8 2.2c.65 5.2 4.55 9.1 9.75 9.75-5.2.65-9.1 4.55-9.75 9.75-.65-5.2-4.55-9.1-9.75-9.75 5.2-.65 9.1-4.55 9.75-9.75Z"/><path d="M19.3 2.3c.25 1.75 1.55 3.05 3.3 3.3-1.75.25-3.05 1.55-3.3 3.3-.25-1.75-1.55-3.05-3.3-3.3 1.75-.25 3.05-1.55 3.3-3.3Z" opacity=".88"/></svg>',
  Orvix:
    '<svg viewBox="0 0 20 20" fill="none" aria-hidden="true"><rect x="2.5" y="2.5" width="6.5" height="6.5" rx="1.8" fill="currentColor"/><rect x="11" y="2.5" width="6.5" height="6.5" rx="1.8" fill="currentColor" opacity=".35"/><rect x="2.5" y="11" width="6.5" height="6.5" rx="1.8" fill="currentColor" opacity=".35"/><rect x="11" y="11" width="6.5" height="6.5" rx="1.8" fill="#10b981"/></svg>',
}

// 获取 Agent 品牌展示元数据。
export function agentMeta(name: string): AgentMeta {
  const key = (name || '').trim()
  return AGENT_META_MAP[key] || { id: key, name: key || 'Orvix', vendor: '', short: key || 'Orvix', defaultModel: '自动（默认模型）' }
}

// 获取对应 Agent 的矢量品牌图标 SVG。
export function agentIconSvg(name: string): string {
  const key = (name || '').trim()
  return AGENT_ICON_SVG[key] || AGENT_ICON_SVG.Orvix
}

const MODEL_ALIASES: Record<string, string> = {
  sonnet: 'Claude Sonnet',
  opus: 'Claude Opus',
  haiku: 'Claude Haiku',
  'codex-mini-latest': 'Codex Mini',
}

const MODEL_WORDS: Record<string, string> = {
  gpt: 'GPT',
  codex: 'Codex',
  claude: 'Claude',
  sonnet: 'Sonnet',
  opus: 'Opus',
  haiku: 'Haiku',
  gemini: 'Gemini',
  pro: 'Pro',
  flash: 'Flash',
  mini: 'Mini',
  nano: 'Nano',
  spark: 'Spark',
  astra: 'Astra',
  neon: 'Neon',
  max: 'Max',
  ultra: 'Ultra',
  lite: 'Lite',
  turbo: 'Turbo',
  preview: 'Preview',
  thinking: 'Thinking',
  exp: 'Exp',
  high: 'High',
  medium: 'Medium',
  low: 'Low',
}

// 将底层 CLI 模型标识格式化为专业易读的展示名称，同时不改动原始发送值。
export function formatModelName(slug: string, agent = ''): string {
  const raw = (slug || '').trim()
  if (!raw) return ''
  const lower = raw.toLowerCase()
  if (MODEL_ALIASES[lower]) return MODEL_ALIASES[lower]

  // 去掉末尾 8 位日期戳与 -latest 标记，保留核心型号。
  let cleaned = raw.replace(/-(?:20\d{6}|latest)$/i, '')

  // 合并 claude 模型中的短横版本号（如 claude-sonnet-4-6 -> claude-sonnet-4.6）。
  if (/^claude-/i.test(cleaned)) {
    cleaned = cleaned.replace(/(^|-)(\d)-(\d)(?=-|$)/g, '$1$2.$3')
  }

  // 处理 Gemini 末尾档位后缀（如 gemini-3.1-pro-high -> Gemini 3.1 Pro (High)）。
  let tierSuffix = ''
  if (/^gemini-/i.test(cleaned)) {
    const tierMatch = cleaned.match(/-(high|medium|low)$/i)
    if (tierMatch) {
      tierSuffix = ` (${MODEL_WORDS[tierMatch[1].toLowerCase()] || tierMatch[1]})`
      cleaned = cleaned.slice(0, -tierMatch[0].length)
    }
  }

  const parts = cleaned.split('-').filter(Boolean)
  if (!parts.length) return raw

  const out: string[] = []
  for (let i = 0; i < parts.length; i++) {
    const p = parts[i]
    const lp = p.toLowerCase()
    // GPT-5.3 / GPT-5.4 / GPT-4o 保留连字符连接。
    if (lp === 'gpt' && i + 1 < parts.length && /^\d/.test(parts[i + 1])) {
      out.push(`GPT-${parts[i + 1]}`)
      i++
      continue
    }
    // OpenAI o 系列推理模型（o1 / o3 / o4-mini）。
    if (/^o\d+[a-z]?$/i.test(lp)) {
      if (i + 1 < parts.length && parts[i + 1].toLowerCase() === 'mini') {
        out.push(`${lp}-mini`)
        i++
      } else {
        out.push(lp)
      }
      continue
    }
    if (MODEL_WORDS[lp]) {
      out.push(MODEL_WORDS[lp])
    } else if (/^\d+(\.\d+)*$/.test(p)) {
      out.push(p)
    } else {
      out.push(p.charAt(0).toUpperCase() + p.slice(1))
    }
  }

  // Claude 简称回落补全品牌前缀。
  if (agent === 'Claude Code' && out.length === 1 && !/^Claude\b/i.test(out[0])) {
    out.unshift('Claude')
  }
  return out.join(' ') + tierSuffix
}

const EFFORT_LABELS: Record<string, { full: string; short: string }> = {
  none: { full: 'None · 关闭推理', short: 'None' },
  minimal: { full: 'Minimal · 极快', short: 'Min' },
  low: { full: 'Low · 轻量', short: 'Low' },
  medium: { full: 'Medium · 均衡', short: 'Med' },
  high: { full: 'High · 深度', short: 'High' },
  xhigh: { full: 'Extra High · 极深', short: 'XHigh' },
  max: { full: 'Max · 最大推理', short: 'Max' },
  ultra: { full: 'Ultra · 超深推理', short: 'Ultra' },
  persistent: { full: 'Persistent · 持续深度', short: 'Pers' },
}

// 格式化推理强度标签，模型选择器可省略档位说明。
export function formatEffortLabel(level: string, withDescription = true): string {
  const key = (level || '').trim().toLowerCase()
  if (!key) return ''
  const label = EFFORT_LABELS[key]?.full
  if (!label) return level.charAt(0).toUpperCase() + level.slice(1)
  return withDescription ? label : label.split(' · ')[0]
}

// 格式化输入栏紧凑推理强度徽章。
export function formatEffortShort(level: string): string {
  const key = (level || '').trim().toLowerCase()
  if (!key) return ''
  return EFFORT_LABELS[key]?.short || level
}
