package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// 只统计当前实例、当前线程在首条用户请求前注入的内容。日志不完整时保留原估算。
func (v *contextParts) readCodexPrefix(home, path, thread, role string) {
	if home == "" || !nativeUUID.MatchString(thread) {
		return
	}
	root := filepath.Join(home, "sessions")
	// 新线程可能尚无日志路径或索引。UUIDv7 前 48 位是创建时间，只查当天目录。
	if path == "" {
		if thread[14] != '7' {
			return
		}
		ms, err := strconv.ParseInt(thread[:8]+thread[9:13], 16, 64)
		if err != nil {
			return
		}
		dir, err := os.OpenRoot(root)
		if err != nil {
			return
		}
		matches, err := fs.Glob(dir.FS(), time.UnixMilli(ms).Format("2006/01/02")+"/rollout-*-"+thread+".jsonl")
		dir.Close()
		if err != nil || len(matches) != 1 {
			return
		}
		path = filepath.Join(root, matches[0])
	}
	if !strings.HasSuffix(path, "-"+thread+".jsonl") {
		return
	}
	path = strings.TrimPrefix(path, `\\?\`)
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return
	}
	f, err := os.OpenInRoot(root, rel)
	if err != nil {
		return
	}
	defer f.Close()
	const limit = 1 << 20
	scan := bufio.NewScanner(io.LimitReader(f, limit))
	scan.Buffer(make([]byte, 32<<10), limit)
	var base string
	var instructions, rules, definitions int64
	for first := true; scan.Scan(); first = false {
		var row struct {
			Type    string
			Payload struct {
				ID, Type, Role string
				Base           struct{ Text string } `json:"base_instructions"`
				Content        json.RawMessage
				Tools          json.RawMessage
			}
		}
		if json.Unmarshal(scan.Bytes(), &row) != nil {
			return
		}
		p := row.Payload
		if first {
			if row.Type != "session_meta" || p.ID != thread {
				return
			}
			base = p.Base.Text
			instructions = estimateContextTokens(base)
			continue
		}
		if row.Type != "response_item" {
			continue
		}
		if p.Type == "additional_tools" && p.Role == "developer" {
			var compact bytes.Buffer
			if len(p.Tools) > 2 && p.Tools[0] == '[' && json.Compact(&compact, p.Tools) == nil {
				definitions = estimateContextTokens(compact.String())
			}
			continue
		}
		if p.Type != "message" || (p.Role != "developer" && p.Role != "user") {
			break
		}
		var content []struct{ Type, Text string }
		if json.Unmarshal(p.Content, &content) != nil {
			return
		}
		if p.Role == "user" {
			var n int64
			for _, c := range content {
				if !strings.HasPrefix(c.Text, "# AGENTS.md instructions for ") && !strings.HasPrefix(c.Text, "<environment_context>") {
					n = 0
					break
				}
				n += estimateContextTokens(c.Text)
			}
			if n == 0 {
				break
			}
			rules += n
			continue
		}
		for _, c := range content {
			if c.Type == "input_text" && c.Text != base && c.Text != role && !strings.HasPrefix(c.Text, "[Orvix ") {
				instructions += estimateContextTokens(c.Text)
			}
		}
	}
	if scan.Err() == nil {
		v.Instructions, v.Rules, v.Definitions = instructions, rules, definitions
	}
}
