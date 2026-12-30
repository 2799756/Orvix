package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

type readRequest struct {
	Item, Before, Message, Image, File int
	Offset                             int64
	Query                              string
	Raw                                bool
}

// 工具只持有已授权的消息范围，不直接访问随工作台更新的会话列表。
type threadReference struct {
	db     *sql.DB
	source int
	rows   map[int]chatMessage
	end    int
}

var referenceSecret = regexp.MustCompile(`(?i)((?:\b[\w.-]*(?:password|passwd|secret|token|api[_-]?key|authorization)|密码|密钥)["']?\s*[:=：]\s*)(?:"[^"\r\n]*"|'[^'\r\n]*'|(?:bearer\s+|basic\s+)?[^\s,;，；}]+)`)

func referenceText(text string) string {
	return referenceSecret.ReplaceAllString(redactExcerpt(text), "${1}[已遮盖]")
}

func (store *chatStore) bindReference(f *uploadedFile) error {
	src := store.find(f.Source)
	if src == nil || src.ID <= 0 || src.ParentID != 0 || src.Detached || store.roots != nil && !src.belongsTo(store.roots) || f.Text != "" || f.Until < 1 || f.Size != 0 {
		return errors.New("引用对话不可用，请移除后重新引用")
	}
	stale := errors.New("引用范围已变化，请重新引用对话")
	s := *src
	if f.Version != "" && f.Version != s.historyKey {
		return stale
	}
	if err := store.ensureBody(&s); err != nil {
		return fmt.Errorf("读取引用对话：%w", err)
	}
	if f.Until > len(s.Messages) || f.LastAt != 0 && s.Messages[f.Until-1].At != f.LastAt {
		return stale
	}
	ref := &threadReference{db: store.db, source: s.ID, end: f.Until, rows: make(map[int]chatMessage)}
	hash := sha256.New()
	enc := json.NewEncoder(hash)
	for i, m := range s.Messages[:f.Until] {
		if m.Maintenance || m.Label == "权限审批" || m.Label == "交互提问" || strings.TrimSpace(m.Body) == "" && len(m.ImageIDs)+len(m.UploadedFiles)+len(m.AttachedFiles) == 0 {
			continue
		}
		if m.User {
			m.Label = "用户"
		} else if m.Label == "" {
			m.Label = s.Lead
		}
		row := chatMessage{Label: m.Label, At: m.At, Body: m.Body, chatImages: m.chatImages, UploadedFiles: m.UploadedFiles, AttachedFiles: m.AttachedFiles}
		ref.rows[i+1] = row
		if err := enc.Encode([]any{i, row}); err != nil {
			return err
		}
	}
	if len(ref.rows) == 0 {
		return errors.New("这段对话暂无可引用的消息")
	}
	id := fmt.Sprintf("thread:%d:%x", s.ID, hash.Sum(nil))
	if f.ID != fmt.Sprintf("thread:%d", s.ID) && f.ID != id {
		return stale
	}
	f.LastAt = s.Messages[f.Until-1].At
	f.ID, f.Version, f.Name, f.reference = id, "", fmt.Sprintf("会话-%d", s.ID), ref
	return nil
}

func (ref *threadReference) read(ctx context.Context, root string, q readRequest) (string, error) {
	if q.Image != 0 || q.File < 0 || q.Before < 0 || q.Before > ref.end || q.Message < 0 || q.Message != 0 && q.Before != 0 {
		return "", errors.New("引用参数无效")
	}
	if q.File != 0 {
		m := ref.rows[q.Message]
		if q.File > len(m.UploadedFiles) {
			return "", errors.New("文件编号无效")
		}
		f := m.UploadedFiles[q.File-1]
		if f.Source != 0 || !resourceKey.MatchString(f.ID) {
			return "", errors.New("不能读取嵌套引用或失效文件")
		}
		child := attachmentSet{root: root, files: []uploadedFile{f}}
		q.Item, q.Message, q.File = 1, 0, 0
		raw, _ := json.Marshal(q)
		return child.read(ctx, raw)
	}
	if q.Message != 0 {
		m, ok := ref.rows[q.Message]
		if !ok {
			return "", errors.New("消息编号无效")
		}
		text := referenceText(m.Body)
		return readAttachmentPage(ctx, strings.NewReader(text), int64(len(text)), q.Offset, q.Query, q.Raw)
	}
	if q.Offset != 0 || q.Raw {
		return "", errors.New("请指定 message 读取消息原文")
	}
	end := ref.end
	if q.Before > 0 {
		end = q.Before - 1
	}
	var out strings.Builder
	for i := end; i > 0; i-- {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		m, ok := ref.rows[i]
		if !ok {
			continue
		}
		text := referenceText(m.Body)
		if !strings.Contains(text, q.Query) {
			continue
		}
		if out.Len() >= 16000 {
			fmt.Fprintf(&out, "更早消息传 before=%d\n", i+1)
			break
		}
		if !q.Raw {
			text = denseText.ReplaceAllString(text, "[长编码已折叠]")
		}
		if len(text) > 4000 {
			text = truncateUTF8Bytes(text, 4000) + "…（传 message 读全文）"
		}
		fmt.Fprintf(&out, "message=%d %s：%s\n", i, referenceText(m.Label), text)
		if len(m.ImageIDs) > 0 {
			fmt.Fprintf(&out, "图片 image=1..%d\n", len(m.ImageIDs))
		}
		for j, f := range m.UploadedFiles {
			if f.Source == 0 && resourceKey.MatchString(f.ID) {
				fmt.Fprintf(&out, "file=%d %q\n", j+1, referenceText(f.Name))
			}
		}
		for _, name := range m.AttachedFiles {
			fmt.Fprintf(&out, "项目文件名 %q\n", referenceText(name))
		}
	}
	if out.Len() == 0 {
		return "没有匹配的消息", nil
	}
	return out.String(), nil
}

func (s *attachmentSet) referenceImage(ctx context.Context, raw json.RawMessage) (string, error) {
	var q readRequest
	if err := json.Unmarshal(raw, &q); err != nil {
		return "", err
	}
	if q.Image == 0 {
		return "", nil
	}
	s.mu.RLock()
	files := s.files
	s.mu.RUnlock()
	if q.Item < 1 || q.Item > len(files) || files[q.Item-1].reference == nil || q.Image < 1 || q.File != 0 || q.Before != 0 || q.Offset != 0 || q.Query != "" || q.Raw {
		return "", errors.New("引用图片参数无效")
	}
	ref := files[q.Item-1].reference
	m := ref.rows[q.Message]
	if q.Image > len(m.ImageIDs) {
		return "", errors.New("图片编号无效")
	}
	id := m.ImageIDs[q.Image-1]
	var url string
	if q.Image <= len(m.images) {
		url = m.images[q.Image-1]
	} else if ref.db != nil {
		if err := ref.db.QueryRowContext(ctx, "SELECT url FROM chat_images WHERE session_id=? AND id=?", ref.source, id).Scan(&url); err != nil {
			return "", errors.New("引用图片已失效")
		}
	}
	if fmt.Sprintf("%x", sha256.Sum256([]byte(url))) != id || checkAttachment(url) != nil {
		return "", errors.New("引用图片已失效或损坏")
	}
	return url, nil
}
