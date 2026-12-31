package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

const historyPageSize = 60

// refreshHistoryKey 为尚未带版本的旧记录生成进程内标识。
func (s *chatSession) refreshHistoryKey() { s.historyKey = id() }

type historyWindow struct {
	Key          string
	Start, Total int
	Messages     []chatMessage
}

// 正文搜索与分页共用会话归属和版本条件。
const historySessionFilter = ` WHERE s.id=? AND s.project=? AND s.dir=? AND s.message_count=?
 AND coalesce(json_extract(s.header,'$.LastMessageAt'),0)=?
 AND (json_extract(s.header,'$.HistoryKey') IS NULL OR json_extract(s.header,'$.HistoryKey')=?)
`

// historyPage 仅从已发布会话定位数据库记录，按消息主键读取指定位置之前的一页。
func (d *dashboard) historyPage(r *http.Request) (historyWindow, error) {
	var page historyWindow
	q := r.URL.Query()
	session, err := strconv.Atoi(q.Get("id"))
	if err != nil || session <= 0 || q.Get("key") == "" {
		return page, fmt.Errorf("会话参数无效")
	}
	d.mu.Lock()
	db := d.history
	var s chatSession
	for i := range d.latest.Chats {
		v := &d.latest.Chats[i]
		if v.ID == session && v.HistoryKey == q.Get("key") && !v.Detached {
			s = *v
			break
		}
	}
	d.mu.Unlock()
	if db == nil || s.historyDir == "" || s.HistoryCount < 1 {
		return page, fmt.Errorf("会话已更新，请重新加载")
	}
	end, err := strconv.Atoi(q.Get("before"))
	if err != nil || end < 1 || end > s.HistoryCount {
		return page, fmt.Errorf("历史消息位置无效")
	}
	page.Key, page.Total, page.Start = s.HistoryKey, s.HistoryCount, max(0, end-historyPageSize)
	rows, err := db.QueryContext(r.Context(), `SELECT m.seq,m.data FROM sessions s JOIN messages m ON m.session_id=s.id`+historySessionFilter+`
 AND m.seq>=? AND m.seq<? ORDER BY m.seq`, s.ID, s.Project, s.historyDir, s.HistoryCount, s.LastMessageAt, s.HistoryKey, page.Start, end)
	if err != nil {
		return page, fmt.Errorf("读取历史消息失败：%w", err)
	}
	defer rows.Close()
	page.Messages = make([]chatMessage, 0, end-page.Start)
	for rows.Next() {
		var seq int
		var raw []byte
		var m chatMessage
		if err = rows.Scan(&seq, &raw); err != nil {
			return page, err
		}
		if seq != page.Start+len(page.Messages) || json.Unmarshal(raw, &m) != nil {
			return page, fmt.Errorf("历史消息异常")
		}
		page.Messages = append(page.Messages, m)
	}
	if err = rows.Err(); err != nil {
		return page, err
	}
	if len(page.Messages) != end-page.Start {
		return page, fmt.Errorf("历史消息已变更或缺失，请重新加载")
	}
	return page, nil
}

type historyHit struct {
	ID           int
	Key, Snippet string
	User         bool
}

// 每个主会话只返回首条匹配的上下文，顺序与会话内查找一致。
func (d *dashboard) searchHistory(r *http.Request) ([]historyHit, error) {
	query := r.URL.Query()
	project := query.Get("project")
	terms := strings.Fields(strings.ToLower(query.Get("q")))
	hits := []historyHit{}
	if len(terms) == 0 {
		return hits, nil
	}
	if len(terms) > 64 {
		return nil, fmt.Errorf("关键词过多")
	}
	d.mu.Lock()
	db, chats := d.history, d.latest.Chats
	d.mu.Unlock()
	for i := range chats {
		s := &chats[i]
		if s.ParentID != 0 || s.Detached || (project != "" && s.Project != project) {
			continue
		}
		if err := r.Context().Err(); err != nil {
			return nil, err
		}
		hit := historyHit{ID: s.ID, Key: s.HistoryKey}
		if s.HistoryKey != "" {
			if db == nil || s.historyDir == "" {
				return nil, fmt.Errorf("历史库不可用")
			}
			if err := hit.searchStored(r, db, s, terms); err != nil {
				return nil, err
			}
		} else {
			for _, m := range s.Messages {
				if hit.match(m.Body, m.User, terms) {
					break
				}
			}
		}
		if hit.Snippet != "" {
			hits = append(hits, hit)
		}
		if len(hits) == 50 {
			break
		}
	}
	return hits, nil
}

// 按会话释放数据库连接，避免一次搜索持续占用写入通道。
func (h *historyHit) searchStored(r *http.Request, db *sql.DB, s *chatSession, terms []string) error {
	rows, err := db.QueryContext(r.Context(), `SELECT json_extract(m.data,'$.Body'),json_extract(m.data,'$.User')
 FROM sessions s JOIN messages m ON m.session_id=s.id`+historySessionFilter+`
 ORDER BY m.seq`, s.ID, s.Project, s.historyDir, s.HistoryCount, s.LastMessageAt, s.HistoryKey)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var body string
		var user bool
		if err := rows.Scan(&body, &user); err != nil {
			return err
		}
		if h.match(body, user, terms) {
			break
		}
	}
	return rows.Err()
}

func (h *historyHit) match(body string, user bool, terms []string) bool {
	lower := strings.ToLower(body)
	first := len(lower)
	for _, term := range terms {
		i := strings.Index(lower, term)
		if i < 0 {
			return false
		}
		first = min(first, i)
	}
	start := max(0, utf8.RuneCountInString(lower[:first])-12)
	chars := []rune(body)
	end := min(len(chars), start+96)
	h.Snippet = string(chars[start:end])
	if start > 0 {
		h.Snippet = "…" + h.Snippet
	}
	if end < len(chars) {
		h.Snippet += "…"
	}
	h.User = user
	return true
}
