package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"image"
	_ "image/gif"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// projectLinkPath 将项目内的绝对路径转换为可逐级校验的相对路径。
func projectLinkPath(dir, name string) string {
	if filepath.IsAbs(name) {
		rel, err := filepath.Rel(dir, name)
		if err != nil {
			return ""
		}
		name = rel
	}
	return filepath.ToSlash(name)
}

// 图片与单文件演示共用目录、文件类型及大小校验。演示只在隔离的子框架里运行。
func (d *dashboard) serveChatPreview(w http.ResponseWriter, r *http.Request) bool {
	demo := r.URL.Path == "/api/chat-demo"
	q := r.URL.Query()
	id, err := strconv.Atoi(q.Get("session"))
	if err != nil || id <= 0 || demo && r.Header.Get("Sec-Fetch-Dest") != "iframe" {
		return false
	}
	d.mu.Lock()
	chatRoot := d.latest.State.dirs[standaloneChat]
	var session *chatSession
	for i := range d.latest.Chats {
		s := &d.latest.Chats[i]
		if s.ID == id && (id == d.latest.Selected || demo && (s.deskObserved || s.ParentID > 0 && s.ParentID == d.latest.Selected)) {
			copy := *s
			session = &copy
			break
		}
	}
	d.mu.Unlock()
	if session == nil || demo && session.Detached {
		return false
	}
	name := q.Get("path")
	dir := ""
	if !session.Detached && session.Project == standaloneChat && filepath.IsAbs(chatRoot) && id > 0 {
		owner := id
		if session.ParentID > 0 {
			owner = session.ParentID
		}
		dir = chatDir(chatRoot, owner)
	} else if !session.Detached && session.Project != standaloneChat {
		if p, err := d.findProject(session.Project); err == nil {
			dir = p.Dir
			if session.WorktreeDir != "" {
				dir = session.WorktreeDir
			}
		}
	}
	// 账号和原生会话均取自工作台快照，消息只能指定 scratch 内的图片。
	if filepath.IsAbs(name) && d.app != nil && filepath.IsAbs(d.app.file) &&
		reviewable(projectLinkPath(filepath.Join(filepath.Dir(d.app.file), "agy-profiles"), name)) {
		dir = filepath.Dir(d.app.file)
		home := agyProfileHome(dir, session.AgyProfile)
		if demo || session.Detached || session.Lead != "Antigravity" || home == "" || !nativeUUID.MatchString(session.agySession) {
			return false
		}
		scratch := filepath.Join(home, ".gemini", "antigravity-cli", "brain", session.agySession, "scratch")
		if !reviewable(projectLinkPath(scratch, name)) || strings.EqualFold(filepath.Ext(name), ".html") || strings.EqualFold(filepath.Ext(name), ".htm") {
			return false
		}
	} else if filepath.IsAbs(name) && reviewable(projectLinkPath(os.TempDir(), name)) {
		dir = os.TempDir()
	}
	rel := projectLinkPath(dir, name)
	if dir == "" || !reviewable(rel) {
		return false
	}
	resolve := !demo && q.Get("resolve") == "1"
	// 独立会话只在自己的工作目录内解析普通文件，绝对路径和预览仍按原类型限制。
	sessionFile := resolve && !session.Detached && session.Project == standaloneChat && !filepath.IsAbs(name)
	ext := strings.ToLower(filepath.Ext(rel))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
		if demo {
			return false
		}
	case ".html", ".htm":
		if !demo && !resolve {
			return false
		}
	default:
		if !sessionFile {
			return false
		}
	}
	root, err := openProjectRoot(dir)
	if err != nil {
		return false
	}
	defer root.Close()
	info, err := projectEntryInfo(root, rel)
	if resolve && errors.Is(err, os.ErrNotExist) {
		w.Header().Set("X-Preview-Error", "missing")
	}
	const limit = 12 << 20
	if err != nil || !info.Mode().IsRegular() || !sessionFile && info.Size() > limit {
		return false
	}
	if resolve {
		w.Header().Set("Content-Type", "application/json")
		return json.NewEncoder(w).Encode(object{"Path": filepath.Join(dir, rel)}) == nil
	}
	f, err := root.Open(rel)
	if err != nil {
		return false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return false
	}
	if demo {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(data)
		return true
	}
	if ext == ".svg" {
		if !validChatSVG(data) {
			return false
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src data:; frame-ancestors 'none'")
		w.Write(data)
		return true
	}
	mime := http.DetectContentType(data)
	if ext == ".jpg" {
		ext = ".jpeg"
	}
	if mime != "image/"+ext[1:] {
		return false
	}
	if ext != ".webp" {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || int64(cfg.Width)*int64(cfg.Height) > 32000000 {
			return false
		}
	}
	w.Header().Set("Content-Type", mime)
	w.Write(data)
	return true
}

// 只接受单个完整的 SVG 文档，脚本和外部资源由图片加载模式及响应策略隔离。
func validChatSVG(data []byte) bool {
	dec := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	depth, found := 0, false
	for {
		token, err := dec.Token()
		if err != nil {
			return err == io.EOF && found && depth == 0
		}
		switch t := token.(type) {
		case xml.StartElement:
			if depth == 0 {
				if found || t.Name.Local != "svg" || t.Name.Space != "http://www.w3.org/2000/svg" {
					return false
				}
				found = true
			}
			depth++
		case xml.EndElement:
			depth--
		case xml.CharData:
			if depth == 0 && len(bytes.TrimSpace(t)) != 0 {
				return false
			}
		}
	}
}
