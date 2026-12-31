package main

import (
	"bytes"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	ansiStripRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)

	jsonLevelRe    = regexp.MustCompile(`(?i)"level"\s*:\s*"?(fatal|crit(?:ical)?|error|err|warn(?:ing)?|info|debug|trace|10|20|30|40|50|60)"?(?:\s*[,}]|\s*$)`)
	kvLevelRe      = regexp.MustCompile(`(?i)(?:^|\s)(?:level|lvl)\s*=\s*"?(fatal|crit(?:ical)?|error|err|warn(?:ing)?|info|debug|trace)"?(?:\s|$)`)
	bracketLevelRe = regexp.MustCompile(`(?i)^\s*(?:\[?(?:\d{4}[-/]\d{2}[-/]\d{2}[T ])?\d{2}:\d{2}:\d{2}(?:[.,]\d+)?(?:Z|[+-]\d{2}:?\d{2})?\]?\s*)?[\[\(<]?\s*(FATAL|CRIT(?:ICAL)?|SEVERE|ERROR|ERR!|WARN(?:ING)?|INFO|DEBUG|TRACE)\s*[\]\)>:]?(?:\s|$)`)
	tsPrefixRe     = regexp.MustCompile(`^\s*\[?(?:\d{4}[-/]\d{2}[-/]\d{2}[T ])?\d{2}:\d{2}:\d{2}(?:[.,]\d+)?(?:Z|[+-]\d{2}:?\d{2})?\]?\s+`)

	benignCandidateRe = regexp.MustCompile(`(?i)err|warn|fail|exception`)
	benignZeroRe      = regexp.MustCompile(`(?i)\b(?:0\s+(?:errors?|err|warnings?|warns?|failed|failures?|exceptions?)|(?:errors?|err|warnings?|failed|failures?|(?:error|err|fail(?:ure)?|warn(?:ing)?)_(?:count|num|total))\s*[:=]\s*0|no\s+(?:errors?|warnings?|failures?|exceptions?)|(?:without|zero)\s+(?:errors?|warnings?))\b`)
	benignSymbolRe    = regexp.MustCompile(`\b[A-Za-z0-9_]*Error(?:Boundary|Handler|Fallback|Page|View|Modal|Toast|Icon|Codes?|Types?|Message|Schema|Config)\b`)
	benignCodeRe      = regexp.MustCompile(`(?i)\bif\s+err\s*!=\s*nil\b`)
	benignHTTP2xxRe   = regexp.MustCompile(`(?i)\b(?:GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)\s+/\S*error\S*\s+(?:HTTP/\S+\s+)?[23]\d\d\b`)
	fatalOverrideRe   = regexp.MustCompile(`(?i)panic:|build failure|caused by:|traceback \(most recent call last\)|Exception\s*:`)
	heuristicErrRe    = regexp.MustCompile(`(?i)Exception\b|\b(?:fatal|severe|panic|critical|error|err!|failed|SyntaxError|TypeError|ReferenceError|RangeError|URIError|EvalError|AggregateError|AssertionError|RuntimeError|ValueError|KeyError|ImportError|ModuleNotFoundError|AttributeError|OSError|IOError|FileNotFoundError)\b|build failure|caused by:|traceback \(most recent call last\)|失败|错误|异常`)
	heuristicWarnRe   = regexp.MustCompile(`(?i)\bwarn(?:ing)?\b|警告`)
	continuationRe    = regexp.MustCompile(`^(?:Caused by:|Suppressed:|\.\.\.\s+\d+\s+(?:more|common frames omitted)|During handling of the above exception|The above exception was the direct cause|goroutine\s+\d+\s+\[|created by\s+|at\s+[A-Za-z0-9_$.<>]+\()`)
)

// stripANSI 去除控制序列以供级别判断、错误摘要与纯文本导出使用。
func stripANSI(s string) string {
	if !strings.ContainsRune(s, '\x1b') {
		return s
	}
	return ansiStripRe.ReplaceAllString(s, "")
}

// normalizeLevelToken 将日志框架级别名或 Pino 数值映射为 info/warn/error。
func normalizeLevelToken(tok string) string {
	switch strings.ToLower(strings.TrimSpace(tok)) {
	case "fatal", "crit", "critical", "severe", "error", "err", "err!", "50", "60":
		return "error"
	case "warn", "warning", "40":
		return "warn"
	default:
		return "info"
	}
}

// classifyLogLevel 优先识别结构化级别，再过滤良性误报词执行启发式分类。
func classifyLogLevel(clean, stream string) (string, bool) {
	trimmed := strings.TrimSpace(clean)
	if trimmed == "" {
		return "info", false
	}
	if stream == "system" {
		if strings.Contains(trimmed, "运行失败") || strings.Contains(trimmed, "自动重启失败") {
			return "error", true
		}
		return "info", true
	}
	var match []string
	if strings.Contains(trimmed, "\"") {
		match = jsonLevelRe.FindStringSubmatch(trimmed)
	}
	if match == nil && strings.Contains(trimmed, "=") {
		match = kvLevelRe.FindStringSubmatch(trimmed)
	}
	if match == nil {
		match = bracketLevelRe.FindStringSubmatch(trimmed)
	}
	if match != nil {
		lvl := normalizeLevelToken(match[1])
		if lvl == "info" && fatalOverrideRe.MatchString(trimmed) {
			return "error", true
		}
		return lvl, true
	}
	if !mayHaveLogDiagnostic(trimmed) {
		return "info", false
	}
	return classifyImplicitLog(trimmed)
}

// 普通短英文日志先排除不含任何诊断关键词的行。长行和 Unicode 交给原正则处理。
func mayHaveLogDiagnostic(line string) bool {
	var lower [512]byte
	if len(line) > len(lower) {
		return true
	}
	for i := 0; i < len(line); i++ {
		c := line[i]
		if c >= utf8.RuneSelf {
			return true
		}
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		lower[i] = c
	}
	s := lower[:len(line)]
	for _, part := range []string{"err", "warn", "fail", "exception", "fatal", "severe", "panic", "critical", "caused", "traceback"} {
		if bytes.Contains(s, []byte(part)) {
			return true
		}
	}
	return false
}

func classifyImplicitLog(trimmed string) (string, bool) {
	scrubbed := trimmed
	if benignCandidateRe.MatchString(trimmed) {
		for _, re := range []*regexp.Regexp{benignZeroRe, benignSymbolRe, benignCodeRe, benignHTTP2xxRe} {
			scrubbed = re.ReplaceAllString(scrubbed, " ")
		}
	}
	if heuristicErrRe.MatchString(scrubbed) {
		return "error", false
	}
	if heuristicWarnRe.MatchString(scrubbed) {
		return "warn", false
	}
	return "info", false
}

// isLogContinuation 判断日志行是否为前一条记录的堆栈或缩进续行。
func isLogContinuation(clean string, explicit bool, prev *LogEntry) bool {
	if prev == nil || explicit || strings.TrimSpace(clean) == "" {
		return false
	}
	if tsPrefixRe.MatchString(clean) {
		return false
	}
	if strings.HasPrefix(clean, "\t") || strings.HasPrefix(clean, "  ") {
		return true
	}
	return continuationRe.MatchString(strings.TrimSpace(clean))
}

// compactErrorSummary 压缩单行错误摘要，供任务状态卡与健康面板直接展示。
func compactErrorSummary(clean string) string {
	return truncateRunes(strings.Join(strings.Fields(clean), " "), 200)
}
