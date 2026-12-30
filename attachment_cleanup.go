package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// 只在工作台加载前回收，未发送草稿、排队消息、共享附件均不可误删。
// 任何持久化来源无法核对时放弃本次清理。启动期间不读取原始附件内容。
func collectResources(file string, db *sql.DB, now time.Time) error {
	root := resourceRoot(file)
	if root == "" || db == nil {
		return nil
	}
	entries, e := os.ReadDir(root)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	var stale []string
	for _, item := range entries {
		if !resourceKey.MatchString(item.Name()) && !strings.HasPrefix(item.Name(), ".upload-") {
			continue
		}
		info, e := item.Info()
		if e != nil {
			return e
		}
		if info.Mode().IsRegular() && now.Sub(info.ModTime()) > 24*time.Hour {
			stale = append(stale, item.Name())
		}
	}
	if len(stale) == 0 {
		return nil
	}
	used := map[string]bool{}
	rows, e := db.Query(`SELECT json_extract(a.value,'$.ID') FROM messages m,json_each(m.data,'$.UploadedFiles') a
 UNION ALL SELECT json_extract(a.value,'$.ID') FROM sessions s,json_each(s.header,'$.Follows') f,json_each(f.value,'$.UploadedFiles') a`)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var key sql.NullString
		if e := rows.Scan(&key); e != nil {
			return e
		}
		used[key.String] = true
	}
	if e = rows.Err(); e != nil {
		return e
	}
	stashes, e := filepath.Glob(filepath.Join(filepath.Dir(file), "prompts-*.bin"))
	if e != nil {
		return e
	}
	for _, path := range stashes {
		data, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		raw, e := projectCipher(data, false)
		if e != nil {
			return e
		}
		var prompts []promptEntry
		if e = json.Unmarshal(raw, &prompts); e != nil {
			return e
		}
		for _, p := range prompts {
			for _, v := range p.Files {
				if len(v) > 0 && v[0] == '{' {
					var a uploadedFile
					if e = json.Unmarshal(v, &a); e != nil {
						return e
					}
					used[a.ID] = true
				}
			}
		}
	}
	r, e := os.OpenRoot(root)
	if e != nil {
		return e
	}
	defer r.Close()
	for _, key := range stale {
		if !used[key] {
			if e = r.Remove(key); e != nil && !os.IsNotExist(e) {
				return e
			}
		}
	}
	return nil
}

// 返回引用该来源的会话，不向客户端提供其他消息内容。
func snapshotOwners(db *sql.DB, source int) ([]int, error) {
	if db == nil || source <= 0 {
		return nil, errors.New("历史数据库不可用")
	}
	rows, e := db.Query(`SELECT DISTINCT session_id FROM messages m, json_each(m.data,'$.UploadedFiles') a
 WHERE session_id<>? AND json_extract(a.value,'$.Source')=? ORDER BY session_id`, source, source)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	ids := []int{}
	for rows.Next() {
		var id int
		if e := rows.Scan(&id); e != nil {
			return nil, e
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// 仅解除已确认会话中的引用关联，不改其他附件、草稿、排队请求或消息正文。
func (store *chatStore) deleteWithSnapshots(source *chatSession, cmd chatCommand) error {
	ids, err := snapshotOwners(store.db, source.ID)
	if err != nil {
		return err
	}
	if !slices.Equal(ids, cmd.SnapshotOwners) {
		return errors.New("引用范围已变化，请重新确认删除")
	}
	targets := []*chatSession{}
	for _, id := range ids {
		s := store.find(id)
		if s == nil || s.interrupted() || store.jobs[id] != nil || len(s.Follows) > 0 {
			return errors.New("有引用会话正在运行或排队，无法移除引用")
		}
		if err := store.ensureBody(s); err != nil {
			return err
		}
		targets = append(targets, s)
	}
	if err := store.stopAndDeleteSession(source, cmd.SendID); err != nil {
		return err
	}
	label := regexp.MustCompile(fmt.Sprintf(`(附件 |、)会话-%d(、| · |$)`, source.ID))
	for _, s := range targets {
		for i := range s.Messages {
			m := &s.Messages[i]
			before := len(m.UploadedFiles)
			m.UploadedFiles = slices.DeleteFunc(slices.Clone(m.UploadedFiles), func(f uploadedFile) bool { return f.Source == source.ID })
			if before != len(m.UploadedFiles) {
				m.Label = label.ReplaceAllString(m.Label, "${1}已移除的对话引用${2}")
				s.saved = false
			}
		}
	}
	return nil
}
