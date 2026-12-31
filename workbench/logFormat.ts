import { escapeHtml } from './escapeHtml'

// 去除 ANSI 控制码用于纯文本搜索、复制和过滤。
export function stripAnsiText(input: string): string {
  if (!input || !input.includes('\x1b')) return input
  return input
    .replace(/\x1b\[[0-9;?]*[ -/]*[@-~]/g, '')
    .replace(/\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)/g, '')
}

const JSON_LEVEL_RE = /"level"\s*:\s*"?(fatal|crit(?:ical)?|error|err|warn(?:ing)?|info|debug|trace|10|20|30|40|50|60)"?(?:\s*[,}]|\s*$)/i
const KV_LEVEL_RE = /(?:^|\s)(?:level|lvl)\s*=\s*"?(fatal|crit(?:ical)?|error|err|warn(?:ing)?|info|debug|trace)"?(?:\s|$)/i
const BRACKET_LEVEL_RE = /^\s*(?:\[?(?:\d{4}[-/]\d{2}[-/]\d{2}[T ])?\d{2}:\d{2}:\d{2}(?:[.,]\d+)?(?:Z|[+-]\d{2}:?\d{2})?\]?\s*)?[\[\(<]?\s*(FATAL|CRIT(?:ICAL)?|SEVERE|ERROR|ERR!|WARN(?:ING)?|INFO|DEBUG|TRACE)\s*[\]\)>:]?(?:\s|$)/i
const TS_PREFIX_RE = /^\s*\[?(?:\d{4}[-/]\d{2}[-/]\d{2}[T ])?\d{2}:\d{2}:\d{2}(?:[.,]\d+)?(?:Z|[+-]\d{2}:?\d{2})?\]?\s+/

const BENIGN_ZERO_RE = /\b(?:0\s+(?:errors?|err|warnings?|warns?|failed|failures?|exceptions?)|(?:errors?|err|warnings?|failed|failures?|(?:error|err|fail(?:ure)?|warn(?:ing)?)_(?:count|num|total))\s*[:=]\s*0|no\s+(?:errors?|warnings?|failures?|exceptions?)|(?:without|zero)\s+(?:errors?|warnings?))\b/gi
const BENIGN_SYMBOL_RE = /\b[A-Za-z0-9_]*Error(?:Boundary|Handler|Fallback|Page|View|Modal|Toast|Icon|Codes?|Types?|Message|Schema|Config)\b/g
const BENIGN_CODE_RE = /\bif\s+err\s*!=\s*nil\b/gi
const BENIGN_HTTP2XX_RE = /\b(?:GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)\s+\/\S*error\S*\s+(?:HTTP\/\S+\s+)?[23]\d\d\b/gi
const FATAL_OVERRIDE_RE = /panic:|build failure|caused by:|traceback \(most recent call last\)|\b[A-Za-z0-9_.]*Exception\s*:/i
const ERROR_LINE_RE = /\b(?:fatal|severe|panic|critical)\b|\bERROR\b|\bERR!\b|\b(?:[a-z0-9_.]*Exception|SyntaxError|TypeError|ReferenceError|RangeError|URIError|EvalError|AggregateError|AssertionError|RuntimeError|ValueError|KeyError|ImportError|ModuleNotFoundError|AttributeError|OSError|IOError|FileNotFoundError)\b|build failure|caused by:|traceback \(most recent call last\)|\berror\s*[:\[]|\berror\b|\bfailed\b|失败|错误|异常/i
const WARN_LINE_RE = /\bwarn(?:ing)?\b|警告/i
const CONTINUATION_RE = /^(?:Caused by:|Suppressed:|\.\.\.\s+\d+\s+(?:more|common frames omitted)|During handling of the above exception|The above exception was the direct cause|goroutine\s+\d+\s+\[|created by\s+|at\s+[A-Za-z0-9_$.<>]+\()/

// 将日志框架级别名与 Pino 数值级别规范化为渲染级别。
function normalizeLogLevelToken(token: string): '' | 'err' | 'warn' {
  const k = token.trim().toLowerCase()
  if (k === 'fatal' || k === 'crit' || k === 'critical' || k === 'severe' || k === 'error' || k === 'err' || k === 'err!' || k === '50' || k === '60') return 'err'
  if (k === 'warn' || k === 'warning' || k === '40') return 'warn'
  return ''
}

// 精准判定单行日志级别，优先结构化级别并过滤 0 errors / ErrorBoundary 等常见误报。
export function classifyLogText(clean: string): { level: '' | 'err' | 'warn'; explicit: boolean } {
  const trimmed = clean.trim()
  if (!trimmed) return { level: '', explicit: false }
  const match = JSON_LEVEL_RE.exec(trimmed) || KV_LEVEL_RE.exec(trimmed) || BRACKET_LEVEL_RE.exec(trimmed)
  if (match) {
    const level = normalizeLogLevelToken(match[1])
    if (!level && FATAL_OVERRIDE_RE.test(trimmed)) return { level: 'err', explicit: true }
    return { level, explicit: true }
  }
  const scrubbed = trimmed
    .replace(BENIGN_ZERO_RE, ' ')
    .replace(BENIGN_SYMBOL_RE, ' ')
    .replace(BENIGN_CODE_RE, ' ')
    .replace(BENIGN_HTTP2XX_RE, ' ')
  if (ERROR_LINE_RE.test(scrubbed)) return { level: 'err', explicit: false }
  if (WARN_LINE_RE.test(scrubbed)) return { level: 'warn', explicit: false }
  return { level: '', explicit: false }
}

// 判断某行是否属于前一条日志记录的多行堆栈或缩进续行。
export function isLogContinuationText(clean: string, explicit: boolean, hasPrev: boolean): boolean {
  if (!hasPrev || explicit || !clean.trim()) return false
  if (TS_PREFIX_RE.test(clean)) return false
  if (clean.startsWith('\t') || clean.startsWith('  ')) return true
  return CONTINUATION_RE.test(clean.trim())
}

const ANSI_FG_CLASS: Record<number, string> = {
  30: 'ansi-black',
  31: 'ansi-red',
  32: 'ansi-green',
  33: 'ansi-yellow',
  34: 'ansi-blue',
  35: 'ansi-magenta',
  36: 'ansi-cyan',
  37: 'ansi-white',
  90: 'ansi-bright-black',
  91: 'ansi-bright-red',
  92: 'ansi-bright-green',
  93: 'ansi-bright-yellow',
  94: 'ansi-bright-blue',
  95: 'ansi-bright-magenta',
  96: 'ansi-bright-cyan',
  97: 'ansi-bright-white',
}

const ANSI_BG_CLASS: Record<number, string> = {
  40: 'ansi-bg-black',
  41: 'ansi-bg-red',
  42: 'ansi-bg-green',
  43: 'ansi-bg-yellow',
  44: 'ansi-bg-blue',
  45: 'ansi-bg-magenta',
  46: 'ansi-bg-cyan',
  47: 'ansi-bg-white',
  100: 'ansi-bg-bright-black',
  101: 'ansi-bg-bright-red',
  102: 'ansi-bg-bright-green',
  103: 'ansi-bg-bright-yellow',
  104: 'ansi-bg-bright-blue',
  105: 'ansi-bg-bright-magenta',
  106: 'ansi-bg-bright-cyan',
  107: 'ansi-bg-bright-white',
}

const ANSI_256_STD_NAMES = [
  'black', 'red', 'green', 'yellow', 'blue', 'magenta', 'cyan', 'white',
  'bright-black', 'bright-red', 'bright-green', 'bright-yellow', 'bright-blue', 'bright-magenta', 'bright-cyan', 'bright-white',
] as const

// 将 xterm 256 色 0–15 映射为主题适配的语义 CSS 类，避免亮/暗主题下硬编码颜色隐身。
function ansi256StdClass(index: number, isFg: boolean): string {
  const n = Math.trunc(index)
  if (!Number.isFinite(n) || n < 0 || n > 15) return ''
  return (isFg ? 'ansi-' : 'ansi-bg-') + ANSI_256_STD_NAMES[n]
}

// 将 xterm 256 色扩展色（16–255）安全转换为十六进制颜色值。
function ansi256Hex(index: number): string {
  const n = Math.trunc(index)
  if (!Number.isFinite(n) || n < 16 || n > 255) return ''
  if (n >= 232) {
    const v = (8 + (n - 232) * 10).toString(16).padStart(2, '0')
    return '#' + v + v + v
  }
  const c = n - 16
  const steps = [0, 95, 135, 175, 215, 255]
  const r = steps[Math.floor(c / 36)].toString(16).padStart(2, '0')
  const g = steps[Math.floor((c % 36) / 6)].toString(16).padStart(2, '0')
  const b = steps[c % 6].toString(16).padStart(2, '0')
  return '#' + r + g + b
}

// 将 24 位真彩色通道严格限定为 0–255 整数，杜绝样式注入。
function ansiRgbColor(r: number, g: number, b: number): string {
  const clamp = (v: number) => Math.max(0, Math.min(255, Math.trunc(Number(v) || 0)))
  return `rgb(${clamp(r)},${clamp(g)},${clamp(b)})`
}

export type AnsiState = {
  fg: string
  fgStyle: string
  bg: string
  bgStyle: string
  bold: boolean
  dim: boolean
  italic: boolean
  underline: boolean
  inverse: boolean
  strike: boolean
}

// 创建初始 ANSI 样式状态，可用于跨行延续。
export function createAnsiState(): AnsiState {
  return { fg: '', fgStyle: '', bg: '', bgStyle: '', bold: false, dim: false, italic: false, underline: false, inverse: false, strike: false }
}

function ansiStateToRender(s: AnsiState) {
  const cls = [
    s.fg, s.bg,
    s.bold ? 'ansi-bold' : '',
    s.dim ? 'ansi-dim' : '',
    s.italic ? 'ansi-italic' : '',
    s.underline ? 'ansi-underline' : '',
    s.inverse ? 'ansi-inverse' : '',
    s.strike ? 'ansi-strike' : '',
  ].filter(Boolean).join(' ')
  const styleParts: string[] = []
  if (s.fgStyle) styleParts.push('color:' + s.fgStyle)
  if (s.bgStyle) styleParts.push('background-color:' + s.bgStyle)
  return { cls, colored: !!(s.fg || s.fgStyle || s.inverse), style: styleParts.join(';') }
}

const FILE_EXTS = 'go|ts|tsx|js|jsx|cjs|mjs|vue|java|kt|py|rs|css|scss|html|json|yaml|yml|toml|sql|xml|ps1|sh|cs|cpp|c|h'
const FILE_LOC_RE = new RegExp(
  `(?<![\\p{L}\\p{N}_/\\\\.:-])([\\p{L}\\p{N}_.-]+(?:[\\\\/][\\p{L}\\p{N}_.-]+)*\\.(?:${FILE_EXTS})):(\\d{1,6})(?::\\d{1,4})?` +
  `|(?<![\\p{L}\\p{N}_/\\\\.:-])([\\p{L}\\p{N}_.-]+(?:[\\\\/][\\p{L}\\p{N}_.-]+)*\\.(?:${FILE_EXTS}))\\((\\d{1,6})(?:,\\d{1,4})?\\)` +
  `|File (["'])([\\p{L}\\p{N}_.-]+(?:[\\\\/][\\p{L}\\p{N}_.-]+)*\\.py)\\5, line (\\d{1,6})` +
  `|([a-zA-Z]:[\\\\/][^\\s<>|":*?]+\\.(?:${FILE_EXTS}))(?::(\\d{1,6})(?::\\d{1,4})?|\\((\\d{1,6})(?:,\\d{1,4})?\\))` +
  `|(http:\\/\\/(?:localhost|127\\.0\\.0\\.1):[1-9]\\d{0,4}(?:\\/[^\\s"'<>)]*)?)`,
  'giu',
)

// 将属于当前项目根目录内的绝对路径收敛为安全相对路径，越界路径一律拒绝。
function resolveProjectAbsFile(absPath: string, projectDir?: string): string {
  if (!projectDir) return ''
  const normRoot = projectDir.replace(/\\/g, '/').replace(/\/+$/, '')
  const normPath = absPath.replace(/\\/g, '/')
  if (!normRoot || normPath.length <= normRoot.length + 1) return ''
  if (!normPath.toLowerCase().startsWith(normRoot.toLowerCase() + '/')) return ''
  const rel = normPath.slice(normRoot.length + 1)
  if (!rel || rel.split('/').some(seg => !seg || seg === '.' || seg === '..')) return ''
  return rel
}

// 根据纯文本偏移记录颜色与修饰符变化，支持 16/256/真彩色、背景色与跨行状态延续。
function ansiStyles(raw: string, state: AnsiState) {
  const initial = ansiStateToRender(state)
  const marks: { at: number; cls: string; style: string; colored: boolean }[] = []
  if (initial.cls || initial.style) marks.push({ at: 0, ...initial })
  if (!raw.includes('\x1b')) return marks
  let removed = 0
  for (const match of raw.matchAll(/\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b\[([0-9;?]*)[ -/]*([@-~])/g)) {
    const at = match.index! - removed
    removed += match[0].length
    if (match[2] !== 'm') continue
    const rawCodes = match[1]
    const codes = rawCodes === '' ? [0] : rawCodes.split(';').map(n => (n === '' ? 0 : Number(n)))
    for (let i = 0; i < codes.length; i++) {
      const c = codes[i]
      if (c === 0) {
        state.fg = state.fgStyle = state.bg = state.bgStyle = ''
        state.bold = state.dim = state.italic = state.underline = state.inverse = state.strike = false
      } else if (c === 1) state.bold = true
      else if (c === 2) state.dim = true
      else if (c === 3) state.italic = true
      else if (c === 4) state.underline = true
      else if (c === 7) state.inverse = true
      else if (c === 9) state.strike = true
      else if (c === 22) { state.bold = false; state.dim = false }
      else if (c === 23) state.italic = false
      else if (c === 24) state.underline = false
      else if (c === 27) state.inverse = false
      else if (c === 29) state.strike = false
      else if (c === 39) { state.fg = ''; state.fgStyle = '' }
      else if (c === 49) { state.bg = ''; state.bgStyle = '' }
      else if (c === 38 || c === 48) {
        const isFg = c === 38
        const mode = codes[i + 1]
        if (mode === 5 && i + 2 < codes.length) {
          const idx = codes[i + 2]
          const stdCls = ansi256StdClass(idx, isFg)
          if (stdCls) {
            if (isFg) { state.fg = stdCls; state.fgStyle = '' }
            else { state.bg = stdCls; state.bgStyle = '' }
          } else {
            const hex = ansi256Hex(idx)
            if (isFg) { state.fg = ''; state.fgStyle = hex }
            else { state.bg = ''; state.bgStyle = hex }
          }
          i += 2
        } else if (mode === 2 && i + 4 < codes.length) {
          const rgb = ansiRgbColor(codes[i + 2], codes[i + 3], codes[i + 4])
          if (isFg) { state.fg = ''; state.fgStyle = rgb }
          else { state.bg = ''; state.bgStyle = rgb }
          i += 4
        } else {
          i += mode === 2 ? 4 : 2
        }
      } else if (ANSI_FG_CLASS[c]) {
        state.fg = ANSI_FG_CLASS[c]
        state.fgStyle = ''
      } else if (ANSI_BG_CLASS[c]) {
        state.bg = ANSI_BG_CLASS[c]
        state.bgStyle = ''
      }
    }
    marks.push({ at, ...ansiStateToRender(state) })
  }
  return marks
}

export type CompiledLogMatcher = {
  active: boolean
  error: string
  test(clean: string): boolean
  ranges(clean: string): [number, number][]
  excluded(clean: string): boolean
}

// 统一编译搜索词、正则表达式、大小写及反向排除词，避免非法正则抛出异常。
export function compileLogSearch(
  query: string,
  opts: { caseSensitive?: boolean; regex?: boolean; exclude?: string } = {},
): CompiledLogMatcher {
  const rawQuery = (query || '').trim()
  const caseSensitive = !!opts.caseSensitive
  const useRegex = !!opts.regex
  const excludeTerms: string[] = []
  let includeQuery = rawQuery

  if (opts.exclude?.trim()) {
    for (const part of opts.exclude.trim().split(/\s+/)) {
      if (part) excludeTerms.push(caseSensitive ? part : part.toLowerCase())
    }
  }
  // 非正则模式下支持 Google 风格 `-noise` 排除词。
  if (!useRegex && rawQuery) {
    const kept: string[] = []
    for (const token of rawQuery.split(/\s+/)) {
      if (token.length > 1 && token.startsWith('-')) {
        excludeTerms.push(caseSensitive ? token.slice(1) : token.slice(1).toLowerCase())
      } else if (token) {
        kept.push(token)
      }
    }
    if (excludeTerms.length > 0 && kept.length !== rawQuery.split(/\s+/).length) {
      includeQuery = kept.join(' ')
    }
  }

  const excluded = (clean: string) => {
    if (!excludeTerms.length) return false
    const hay = caseSensitive ? clean : clean.toLowerCase()
    return excludeTerms.some(term => hay.includes(term))
  }

  if (!includeQuery) {
    return { active: false, error: '', test: () => true, ranges: () => [], excluded }
  }

  if (useRegex) {
    if (includeQuery.length > 200) {
      return { active: false, error: '正则表达式过长（最多 200 字符）', test: () => true, ranges: () => [], excluded }
    }
    try {
      const re = new RegExp(includeQuery, caseSensitive ? 'g' : 'gi')
      return {
        active: true,
        error: '',
        test: clean => {
          re.lastIndex = 0
          return re.test(clean)
        },
        ranges: clean => {
          const hits: [number, number][] = []
          re.lastIndex = 0
          let m: RegExpExecArray | null
          let guard = 0
          while ((m = re.exec(clean)) !== null && guard++ < 256) {
            if (m[0].length === 0) {
              re.lastIndex++
              continue
            }
            hits.push([m.index, m.index + m[0].length])
          }
          return hits
        },
        excluded,
      }
    } catch {
      return { active: false, error: '正则表达式语法无效', test: () => true, ranges: () => [], excluded }
    }
  }

  const needle = caseSensitive ? includeQuery : includeQuery.toLowerCase()
  return {
    active: true,
    error: '',
    test: clean => (caseSensitive ? clean : clean.toLowerCase()).includes(needle),
    ranges: clean => {
      const hay = caseSensitive ? clean : clean.toLowerCase()
      const hits: [number, number][] = []
      let from = 0
      while (hits.length < 256) {
        const at = hay.indexOf(needle, from)
        if (at < 0) break
        hits.push([at, at + needle.length])
        from = at + needle.length
      }
      return hits
    },
    excluded,
  }
}

export type ParsedJsonLog = {
  level?: '' | 'err' | 'warn'
  time?: string
  msg: string
  fields: { key: string; value: string }[]
  readonly pretty: string
}

// 仅在展开单条结构化 JSON 日志时按需美化，避免大量日志急切序列化占用内存。
export function formatJsonLogPretty(clean: string): string {
  const trimmed = clean.trim()
  if (!trimmed) return ''
  try {
    return JSON.stringify(JSON.parse(trimmed), null, 2)
  } catch {
    return trimmed
  }
}

// 识别结构化单行 JSON 日志并提取摘要字段，美化文本按需惰性计算。
export function parseJsonLogLine(clean: string): ParsedJsonLog | null {
  const trimmed = clean.trim()
  if (trimmed.length < 6 || trimmed.length > 16384 || trimmed[0] !== '{' || trimmed[trimmed.length - 1] !== '}') return null
  try {
    const obj = JSON.parse(trimmed)
    if (!obj || typeof obj !== 'object' || Array.isArray(obj)) return null
    const entries = Object.entries(obj as Record<string, unknown>)
    if (entries.length < 2 && !('msg' in obj || 'message' in obj || 'error' in obj || 'err' in obj)) return null
    const rawLevel = obj.level ?? obj.lvl ?? obj.severity
    const level = rawLevel != null ? normalizeLogLevelToken(String(rawLevel)) : undefined
    const rawTime = obj.time ?? obj.timestamp ?? obj.ts ?? obj['@timestamp']
    const time = rawTime != null ? String(rawTime) : undefined
    const rawMsg = obj.msg ?? obj.message ?? obj.error ?? obj.err ?? ''
    const msg = typeof rawMsg === 'string' ? rawMsg : rawMsg ? JSON.stringify(rawMsg) : ''
    const skip = new Set(['level', 'lvl', 'severity', 'time', 'timestamp', 'ts', '@timestamp', 'msg', 'message'])
    const fields: { key: string; value: string }[] = []
    for (const [key, val] of entries) {
      if (skip.has(key) || val === undefined) continue
      const text = typeof val === 'string' ? val : JSON.stringify(val)
      fields.push({ key, value: text.length > 80 ? text.slice(0, 77) + '…' : text })
      if (fields.length >= 8) break
    }
    return {
      level,
      time,
      msg,
      fields,
      get pretty() {
        return formatJsonLogPretty(trimmed)
      },
    }
  } catch {
    return null
  }
}

// 按纯文本偏移将 ANSI 颜色、搜索高亮、项目文件与本机地址链接无损合成为安全 HTML。
// 仅补齐没有原生前景色的日志，按纯文本位置着色，不修改搜索、复制或定位内容。
// 在筛选和虚拟滚动前记录行首状态，避免不同服务间串色。
export function lineAnsiState(raw: string, state: AnsiState) {
  const before = state.fg || state.bg || state.fgStyle || state.bgStyle || state.bold ||
    state.dim || state.italic || state.underline || state.inverse || state.strike ? {...state} : undefined
  if (raw.includes('\x1b')) ansiStyles(raw, state)
  return before
}

const JVM_FRAME = /^\s*at\s+(?:[\w.@-]+\/+)?((?:[\p{L}\w$]+\.)*)[\p{L}\w$]+\.[\p{L}\w$<>-]+\(([\p{L}\w$-]+\.(?:java|kt)):\d+\)/u
const LIBRARY_PACKAGE = /^(?:java|javax|jdk|sun|kotlin|jakarta|org\.springframework|org\.apache\.catalina|com\.sun)\./

function logColors(clean: string, frame: RegExpExecArray | null) {
  if (frame) {
    const start = frame[0].indexOf('at ') + 3
    return [{at:start,cls:LIBRARY_PACKAGE.test(frame[1]) ? 'ansi-bright-black' : 'logApplicationFrame'},
      {at:frame[0].indexOf('('),cls:''}]
  }
  const cause = /^\s*(?:(?:Caused by:|Suppressed:|Exception in thread "[^"]+")\s*)?(?:[\w$]+\.)*[\w$]*(?:Exception|Error|Throwable)(?=:|\s*$)/.exec(clean)
  if (cause) return [{at:0,cls:'ansi-red ansi-bold'},{at:cause[0].length,cls:'ansi-red'}]
  const m = JSON_LEVEL_RE.exec(clean) || KV_LEVEL_RE.exec(clean) || BRACKET_LEVEL_RE.exec(clean)
  if (!m) return []
  const token = m[1]
  const start = m.index + m[0].lastIndexOf(token)
  const level = normalizeLogLevelToken(token)
  const color = level === 'err' ? 'red' : level ? 'yellow' : /^(info|30)$/i.test(token) ? 'green' : 'blue'
  const ranges = [{start, end:start + token.length, color}]
  const prefix = TS_PREFIX_RE.exec(clean)
  if (prefix && prefix[0].length <= start) ranges.unshift({start:0,end:prefix[0].length,color:'bright-black'})
  const fields = /\|\s*([^|]+?)\s*\|\s*([\w.$-]+)\s*(?:--?>|:)/.exec(clean)
    || /\[([^\]]+)\]\s+([\w.$-]+)\s*:/.exec(clean)
  if (fields && fields.index >= start + token.length) {
    const thread = fields.index + fields[0].indexOf(fields[1])
    const logger = fields.index + fields[0].lastIndexOf(fields[2])
    ranges.push({start:thread,end:thread+fields[1].length,color:'bright-black'},
      {start:logger,end:logger+fields[2].length,color:'cyan'})
  }
  return ranges.flatMap(r => [{at:r.start,cls:'ansi-'+r.color,style:''},{at:r.end,cls:'',style:''}])
}

export function renderAnsiLineHtml(
  raw: string,
  clean: string,
  matcher: CompiledLogMatcher,
  linkFiles: boolean,
  projectDir?: string,
  ansiState: AnsiState = createAnsiState(),
): string {
  const styles = ansiStyles(raw, ansiState)
  if (!clean) return '&nbsp;'
  const frame = JVM_FRAME.exec(clean)
  const colors = logColors(clean, frame)
  let colorIdx = 0
  let fallback = ''
  const hits = matcher.active ? matcher.ranges(clean) : []
  let hitIdx = 0
  let pos = 0
  let styleIdx = 0
  let curCls = ''
  let curStyle = ''
  let html = ''

  function emit(end: number) {
    while (pos < end) {
      while (styleIdx < styles.length && styles[styleIdx].at <= pos) {
        curCls = styles[styleIdx].cls
        curStyle = styles[styleIdx].style
        styleIdx++
      }
      while (colorIdx < colors.length && colors[colorIdx].at <= pos) fallback = colors[colorIdx++].cls
      while (hitIdx < hits.length && hits[hitIdx][1] <= pos) hitIdx++
      const curHit = hits[hitIdx]
      const marked = !!curHit && pos >= curHit[0] && pos < curHit[1]
      const nextHitStop = curHit ? (marked ? curHit[1] : curHit[0]) : end
      const stop = Math.min(end, styles[styleIdx]?.at ?? end, colors[colorIdx]?.at ?? end, nextHitStop)
      if (stop <= pos) break
      let part = escapeHtml(clean.slice(pos, stop))
      if (marked) part = '<mark class="logHit">' + part + '</mark>'
      const nativeColor = styles[styleIdx - 1]?.colored
      const cls = nativeColor || !fallback ? curCls : curCls ? curCls + ' ' + fallback : fallback
      if (cls || curStyle) {
        const clsAttr = cls ? ' class="' + cls + '"' : ''
        const styAttr = curStyle ? ' style="' + curStyle + '"' : ''
        html += '<span' + clsAttr + styAttr + '>' + part + '</span>'
      } else {
        html += part
      }
      pos = stop
    }
  }

  if (linkFiles && (clean.includes(':') || clean.includes('(') || clean.includes('File '))) {
    FILE_LOC_RE.lastIndex = 0
    for (const m of clean.matchAll(FILE_LOC_RE)) {
      const url = m[11]
      if (url) {
        emit(m.index!)
        const safeUrl = escapeHtml(url)
        html += '<button type="button" class="logUrlLink" data-open-url="' + safeUrl + '" title="在浏览器打开 ' + safeUrl + '">'
        emit(m.index! + m[0].length)
        html += '</button>'
        continue
      }
      let file = ''
      let line = ''
      if (m[1]) {
        file = m[1].replace(/\\/g, '/').replace(/^\.\//, '')
        line = m[2]
      } else if (m[3]) {
        file = m[3].replace(/\\/g, '/').replace(/^\.\//, '')
        line = m[4]
      } else if (m[6]) {
        file = m[6].replace(/\\/g, '/').replace(/^\.\//, '')
        line = m[7]
      } else if (m[8]) {
        file = resolveProjectAbsFile(m[8], projectDir)
        line = m[9] || m[10] || ''
      }
      const source = frame && file === frame[2] && m.index === frame[0].indexOf('(') + 1
      if (source && frame) {
        if (LIBRARY_PACKAGE.test(frame[1])) continue
        file = frame[1].replaceAll('.', '/') + file
      }
      if (!file || file.split('/').includes('..') || Number(line) < 1) continue
      emit(m.index!)
      const path = escapeHtml(file)
      html += '<button type="button" class="logFileLink" data-open-file="' + path + '" data-open-line="' + line + '"' + (source ? ' data-jvm="1"' : '') + ' title="定位 ' + path + ':' + line + '">'
      emit(m.index! + m[0].length)
      html += '</button>'
    }
  }
  emit(clean.length)
  return html
}

export type ErrorGroup = {
  signature: string
  count: number
  sample: string
}

export type LogRenderOptions = {
  terminal?: boolean
  levelFilter?: 'all' | 'err' | 'warn' | 'warnOnly' | 'info'
  foldDuplicates?: boolean
  linkFiles?: boolean
  sinceMinutes?: number
  nowMs?: number
  caseSensitive?: boolean
  regex?: boolean
  exclude?: string
  filterMode?: 'filter' | 'find'
  contextLines?: number
  projectDir?: string
}

const LOG_FULL_TIME_RE = /\b(\d{4})[-/](\d{2})[-/](\d{2})[T ](\d{2}):(\d{2}):(\d{2})(?:[.,](\d+))?(Z|[+-]\d{2}:?\d{2})?(?!\d)/
const LOG_HMS_RE = /\b([01]\d|2[0-3]):([0-5]\d):([0-5]\d)\b/

// 从日志行解析本机时间戳，用于按时间窗口筛选，无法解析时返回 null。
export function parseLogTimestamp(line: string, nowMs: number): number | null {
  const full = LOG_FULL_TIME_RE.exec(line)
  if (full) {
    const normalized = full[1]+'-'+full[2]+'-'+full[3]+'T'+full[4]+':'+full[5]+':'+full[6]+'.'+(full[7] || '').padEnd(3,'0').slice(0,3)+(full[8] || '')
    const ms = Date.parse(normalized)
    return Number.isFinite(ms) ? ms : null
  }
  const hms = LOG_HMS_RE.exec(line)
  if (hms) {
    const d = new Date(nowMs)
    d.setHours(Number(hms[1]), Number(hms[2]), Number(hms[3]), 0)
    // 跨午夜日志（比当前时间晚超过 10 分钟）自动归入前一日。
    if (d.getTime() - nowMs > 10 * 60_000) d.setDate(d.getDate() - 1)
    return d.getTime()
  }
  return null
}

export type RenderedLogs = {
  promptHtml?: string
  html: string
  plain: string
  total: number
  matched: number
  visible: number
  errorCount: number
  warnCount: number
  errorGroups: ErrorGroup[]
  regexError?: string
}

// 折叠仅忽略时间差异，避免合并端口、状态码或路径不同的输出。
export function withoutTimestamp(line: string): string {
  return line
    .replace(/^\s*(\[?)(?:\d{4}[-/]\d{2}[-/]\d{2}[T ])?\d{2}:\d{2}:\d{2}(?:[.,]\d+)?(?:Z|[+-]\d{2}:?\d{2})?\]?\s*/, '')
}

// 错误聚合允许归并相似的地址，不影响可复制的原始行。
export function errorSignature(line: string): string {
  return withoutTimestamp(line)
    .replace(/0x[0-9a-fA-F]+/g, '0x*')
    .replace(/\b\d{3,}\b/g, '#')
    .replace(/\s+/g, ' ')
    .trim()
    .slice(0, 140)
}

// 渲染带完整 ANSI 颜色、精准级别、堆栈续行、错误聚合、重复折叠与路径定位的日志文本。
export function renderAnsiLogs(
  raw: string,
  query = '',
  errorsOnly = false,
  maxLines = 2500,
  opts: LogRenderOptions = {},
): RenderedLogs {
  if (!raw) return { html: '', plain: '', total: 0, matched: 0, visible: 0, errorCount: 0, warnCount: 0, errorGroups: [] }
  const allLines = raw.replace(/\r\n/g, '\n').split('\n')
  if (!allLines.at(-1)) allLines.pop()
  const matcher = compileLogSearch(query, opts)
  const levelFilter = errorsOnly ? 'err' : (opts.levelFilter || 'all')
  const foldDuplicates = !!opts.foldDuplicates
  const linkFiles = !!opts.linkFiles
  const filterMode = opts.filterMode || 'filter'
  const sinceMinutes = opts.sinceMinutes && opts.sinceMinutes > 0 ? opts.sinceMinutes : 0
  const nowMs = opts.nowMs ?? Date.now()
  const cutoffMs = sinceMinutes ? nowMs - sinceMinutes * 60_000 : 0
  let lastTimeInRange = true
  let prevLevel: '' | 'err' | 'warn' = ''
  let hasPrev = false
  // 复制和检索保留全部匹配文本，渲染信息只保留最后一屏的行。
  const plain: string[] = []
  const capacity = maxLines > 0 ? maxLines : allLines.length
  const ansiState = createAnsiState()
  const kept: { ansi?: AnsiState; raw: string; clean: string; level: '' | 'err' | 'warn'; continuation: boolean; repeat: number; no: number }[] = []
  const groupMap = new Map<string, ErrorGroup>()
  let errorCount = 0
  let warnCount = 0
  for (const [index, line] of allLines.entries()) {
    const ansi = lineAnsiState(line, ansiState)
    const clean = stripAnsiText(line)
    if (cutoffMs) {
      const ts = parseLogTimestamp(clean, nowMs)
      if (ts !== null) lastTimeInRange = ts >= cutoffMs
      if (!lastTimeInRange) {
        hasPrev = false
        prevLevel = ''
        continue
      }
    }
    const cls = classifyLogText(clean)
    const continuation = isLogContinuationText(clean, cls.explicit, hasPrev)
    const level: '' | 'err' | 'warn' = continuation && !cls.level && prevLevel ? prevLevel : cls.level
    hasPrev = true
    prevLevel = level

    if (level === 'err' && !continuation) {
      errorCount++
      const sig = errorSignature(clean) || clean.slice(0, 80)
      const hit = groupMap.get(sig)
      if (hit) hit.count++
      else if (groupMap.size < 32) groupMap.set(sig, { signature: sig, count: 1, sample: clean.slice(0, 180) })
    } else if (level === 'warn' && !continuation) {
      warnCount++
    }
    if (matcher.excluded(clean)) continue
    if (levelFilter === 'err' && level !== 'err') continue
    if (levelFilter === 'warn' && level !== 'warn' && level !== 'err') continue
    if (levelFilter === 'warnOnly' && level !== 'warn') continue
    if (levelFilter === 'info' && (level === 'err' || level === 'warn')) continue
    if (filterMode === 'filter' && matcher.active && !matcher.test(clean)) continue

    if (foldDuplicates && kept.length > 0 && clean.trim() !== '') {
      const prev = kept[(plain.length - 1) % capacity]
      if (prev.no + prev.repeat === index + 1 && prev.level === level && withoutTimestamp(prev.clean) === withoutTimestamp(clean)) {
        prev.repeat++
        continue
      }
    }
    kept[plain.length % capacity] = { ansi, raw: line, clean, level, continuation, repeat: 1, no: index + 1 }
    plain.push(clean)
  }
  const start = plain.length > capacity ? plain.length % capacity : 0
  const sliced = start ? kept.slice(start).concat(kept.slice(0, start)) : kept
  let promptHtml: string | undefined
  const html = sliced
    .map(item => {
      const cls = [
        'logLine',
        item.level ? `log-${item.level}` : '',
        item.continuation ? 'log-cont' : '',
      ].filter(Boolean).join(' ')
      const badge = item.repeat > 1 ? `<span class="logRepeatTag">×${item.repeat}</span>` : ''
      const content = renderAnsiLineHtml(item.raw, item.clean, matcher, linkFiles, opts.projectDir, item.ansi) + badge
      // Shell 的提示符通常没有换行。保留 ANSI 状态，让输入紧跟最后一段输出。
      if (opts.terminal && item.no === allLines.length && !raw.endsWith('\n')) {
        promptHtml = content
        return ''
      }
      return `<div class="${cls}" data-line="${item.no}">${content}</div>`
    })
    .join('')
  const errorGroups = [...groupMap.values()].sort((a, b) => b.count - a.count).slice(0, 8)
  return {
    html,
    promptHtml,
    plain: plain.join('\n'),
    total: allLines.length,
    matched: plain.length,
    visible: sliced.length,
    errorCount,
    warnCount,
    errorGroups,
    regexError: matcher.error || undefined,
  }
}
