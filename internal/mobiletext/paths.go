// Package mobiletext formats already redacted conversation text for mobile clients.
package mobiletext

import (
	"io/fs"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	pathStart = regexp.MustCompile(`(?i)(?:https?|conversation)://|file:///|/?[a-z]:[\\/]|\\\\|/`)
	fileName  = regexp.MustCompile(`(?i)\.[a-z0-9]{1,16}(?::\d+(?:[:-]\d+)?|#L\d+(?:C\d+)?(?:-L?\d+)?)?$`)
	// Unquoted Windows paths can contain spaces in directory names.
	winDirs = regexp.MustCompile("^(?:[^\\\\/:*?\"<>|\r\n\t`，。；、（）,;()\\[\\]]+\\\\)+")
)

// Paths keeps Markdown delimiters intact. Only a known project prefix can
// expose subdirectories. Elsewhere, keep at most the final file name.
func Paths(text, root string) string {
	root = strings.TrimRight(strings.ReplaceAll(root, "\\", "/"), "/")
	var out strings.Builder
	start := 0
	for pos := 0; pos < len(text); {
		loc := pathStart.FindStringIndex(text[pos:])
		if loc == nil {
			break
		}
		i := pos + loc[0]
		pos += loc[1]
		prefix := text[i:pos]
		if strings.HasSuffix(prefix, "://") {
			if end := strings.IndexAny(text[pos:], " \t\r\n`<>\"'|)，。；、）"); end >= 0 {
				pos += end
				continue
			}
			break
		}
		prev, _ := utf8.DecodeLastRuneInString(text[:i])
		if prefix == "/" && (i > 0 && !strings.ContainsRune(" \t\r\n`\"'([{=：:，。（、*|", prev) ||
			pos == len(text) || strings.IndexByte(" \t\r\n", text[pos]) >= 0) {
			continue
		}
		from := i
		if strings.HasPrefix(prefix, "/") && len(prefix) > 1 {
			from++
		}
		if strings.EqualFold(prefix, "file:///") {
			from = pos
			if len(text[from:]) < 2 || text[from+1] != ':' {
				from--
			}
		}
		// Consume the project prefix before looking for a word boundary.
		if n := len(root); n > 0 && len(text)-from >= n && sameRoot(strings.ReplaceAll(text[from:from+n], "\\", "/"), root) {
			pos = max(pos, from+n)
		}
		stops := "\t\r\n`<>\"'|()[]，。；、（）,;*"
		if prev != '`' && prev != '"' && prev != '\'' && !strings.HasSuffix(text[:i], "](") {
			stops += " "
			if strings.Contains(prefix, "\\") {
				pos += len(winDirs.FindString(text[pos:]))
			}
		}
		end := strings.IndexAny(text[pos:], stops)
		if end < 0 {
			end = len(text) - pos
		}
		pos += end
		if pos > from && text[pos-1] == '.' && !strings.HasSuffix(text[from:pos], "..") {
			pos--
		}
		value := strings.ReplaceAll(text[from:pos], "\\", "/")
		out.WriteString(text[start:i])
		out.WriteString(shortPath(value, root))
		start = pos
	}
	if start == 0 {
		return text
	}
	out.WriteString(text[start:])
	return out.String()
}

func sameRoot(candidate, root string) bool {
	return candidate == root || (strings.HasPrefix(root, "//") || len(root) > 1 && root[1] == ':') && strings.EqualFold(candidate, root)
}

func shortPath(value, root string) string {
	if root != "" && sameRoot(value, root) {
		return "."
	}
	if n := len(root); n > 0 && len(value) > n && value[n] == '/' && sameRoot(value[:n], root) && fs.ValidPath(value[n+1:]) {
		return value[n+1:]
	}
	name := path.Base(value)
	if !strings.HasPrefix(name, ".") && fileName.MatchString(name) {
		return name
	}
	return "[路径]"
}
