package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// agy 有时已写入最终回复并进入 IDLE，却仍在等后台清理，未发送 end_turn。
// 只核对当前账号、本轮输入和最后一步，不从日志补写任何回复内容。
func (t *acpTurn) nativeFinished(ctx context.Context, started time.Time) bool {
	if t.q.agyHome == "" || !nativeUUID.MatchString(t.session) || t.warningStart != 0 || len(t.tools) != 0 || t.question != nil || strings.TrimSpace(t.answer.String()) == "" {
		return false
	}
	base := filepath.Join(t.q.agyHome, ".gemini", "antigravity-cli")
	path := filepath.ToSlash(filepath.Join(base, "conversation_summaries.db"))
	uri := url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(path, "/"), RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return false
	}
	defer db.Close()
	var count int
	var input time.Time
	err = db.QueryRowContext(ctx, `SELECT step_count,last_user_input_time FROM conversation_summaries
 WHERE conversation_id=? AND status='CASCADE_RUN_STATUS_IDLE' AND killed=0 AND has_waiting_steps=0`, t.session).Scan(&count, &input)
	if err != nil || count < 1 || input.Before(started) {
		return false
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return false
	}
	defer root.Close()
	f, err := root.Open(filepath.Join("brain", t.session, ".system_generated", "logs", "transcript_full.jsonl"))
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return false
	}
	const limit = 2 << 20
	tail, err := io.ReadAll(io.NewSectionReader(f, max(0, info.Size()-limit), min(info.Size(), limit)))
	if err != nil {
		return false
	}
	tail = bytes.TrimSpace(tail)
	var step struct {
		Index                         *int `json:"step_index"`
		Source, Type, Status, Content string
		Calls                         []json.RawMessage `json:"tool_calls"`
		Truncated                     []string          `json:"truncated_fields"`
	}
	return json.Unmarshal(tail[bytes.LastIndexByte(tail, '\n')+1:], &step) == nil && step.Index != nil && *step.Index == count-1 &&
		step.Source == "MODEL" && step.Type == "PLANNER_RESPONSE" && step.Status == "DONE" && len(step.Calls) == 0 && len(step.Truncated) == 0 &&
		strings.TrimSpace(step.Content) == strings.TrimSpace(t.answer.String())
}
