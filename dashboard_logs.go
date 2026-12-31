package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// parseLogStreamTasks 解析 tasks 参数，支持单个/多个任务编号或 all 聚合流。
func parseLogStreamTasks(raw string) ([]string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.EqualFold(raw, "all") {
		return nil, true
	}
	var ids []string
	seen := make(map[string]bool)
	for part := range strings.SplitSeq(raw, ",") {
		if id := strings.TrimSpace(part); id != "" {
			if strings.EqualFold(id, "all") {
				return nil, true
			}
			if !seen[id] {
				ids = append(ids, id)
				seen[id] = true
			}
		}
	}
	return ids, len(ids) == 0
}

// serveLogStream 以 120ms 合帧 SSE 增量推送结构化日志，不争抢任何业务写锁。
func (d *dashboard) serveLogStream(out http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	taskIDs, all := parseLogStreamTasks(q.Get("tasks"))
	since, _ := strconv.ParseUint(strings.TrimSpace(q.Get("since")), 10, 64)
	prev := q.Get("prev") == "1" || strings.EqualFold(q.Get("prev"), "true")

	send := eventSender(out)

	var sub *logSubscriber
	if !prev {
		var unsub func()
		sub, unsub = d.app.SubscribeLogs(taskIDs, all)
		defer unsub()
	}

	entries, hasPrev, truncated, lastID, highWater, hasMore := d.app.logEntriesSnapshotBounded(taskIDs, all, since, prev)
	if !prev {
		if since > 0 {
			for _, id := range sub.takeResetsUpTo(highWater) {
				if !send(eventBytes("log-reset", object{"taskId": id})) {
					return
				}
			}
		} else {
			sub.discardResetsUpTo(highWater)
		}
	}
	if entries == nil {
		entries = []LogEntry{}
	}
	if !send(eventBytes("log-snapshot", object{
		"entries":   entries,
		"hasPrev":   hasPrev,
		"truncated": truncated,
		"lastId":    lastID,
	})) {
		return
	}

	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()

	// 历史快照只保留心跳，nil 通道不会唤醒订阅循环。
	var subCh <-chan struct{}
	if sub != nil {
		subCh = sub.ch
	}
	var flushTimer *time.Timer
	var flushCh <-chan time.Time
	armFlush := func() {
		if flushTimer == nil {
			flushTimer = time.NewTimer(120 * time.Millisecond)
			flushCh = flushTimer.C
		}
		// 合帧窗口激活期间暂挂订阅监听，避免高频日志写入空转唤醒 SSE 协程。
		subCh = nil
	}
	defer func() {
		if flushTimer != nil {
			flushTimer.Stop()
		}
	}()
	if sub != nil && hasMore {
		armFlush()
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case <-subCh:
			armFlush()
		case <-flushCh:
			flushTimer = nil
			flushCh = nil
			select {
			case <-sub.ch:
			default:
			}
			subCh = sub.ch
			for _, id := range sub.takeResets() {
				if !send(eventBytes("log-reset", object{"taskId": id})) {
					return
				}
			}
			batch, _, _, nextID, _, more := d.app.logEntriesSnapshotBounded(taskIDs, all, lastID, false)
			if len(batch) > 0 {
				lastID = nextID
				if !send(eventBytes("log-append", object{
					"entries": batch,
					"lastId":  lastID,
				})) {
					return
				}
			}
			if more {
				armFlush()
			}
		case <-ping.C:
			if !send([]byte(": ping\n\n")) {
				return
			}
		}
	}
}

// serveLogExport 导出指定任务当前或上次运行的纯文本日志文件。
func (d *dashboard) serveLogExport(out http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	taskID := strings.TrimSpace(q.Get("task"))
	prev := q.Get("prev") == "1" || strings.EqualFold(q.Get("prev"), "true")
	name, content, ok := d.app.ExportLogs(taskID, prev)
	if !ok {
		out.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(out).Encode(object{"error": "暂无可导出的日志"})
		return
	}
	h := out.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
	_, _ = io.WriteString(out, content)
}
