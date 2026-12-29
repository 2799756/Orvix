package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestACPMissingEnd(t *testing.T) {
	const session = "11111111-1111-4111-8111-111111111111"
	home := t.TempDir()
	base := filepath.Join(home, ".gemini", "antigravity-cli")
	dir := filepath.Join(base, "brain", session, ".system_generated", "logs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(base, "conversation_summaries.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`CREATE TABLE conversation_summaries(conversation_id text,step_count integer,status text,not_fully_idle integer,killed integer,has_waiting_steps integer,last_user_input_time datetime)`); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		if _, err := db.Exec("INSERT INTO conversation_summaries VALUES (?,239,'CASCADE_RUN_STATUS_IDLE',1,0,0,?)", session, start.Add(time.Second)); err != nil {
			t.Fatal(err)
		}
		line := `{"step_index":238,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"完成"}`
		if err := os.WriteFile(filepath.Join(dir, "transcript_full.jsonl"), []byte(line+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		frames := make(chan acpFrame, 1)
		var f acpFrame
		if err := json.Unmarshal([]byte(strings.Replace(acpMessage, "session-A", session, 1)), &f); err != nil {
			t.Fatal(err)
		}
		frames <- f
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		c := acpClient{ctx: ctx, frames: frames, out: json.NewEncoder(io.Discard)}
		body, err := c.runSession(acpSession{SessionID: session}, agentRequest{agyHome: home}, "", "开始", &callStat{}, nil, func(agentEvent) {})
		if err != nil {
			t.Fatal("缺失 end_turn 后仍在等待", err)
		}
		if body != "完成" || !c.missingEnd || time.Since(start) < time.Minute {
			t.Fatalf("unexpected recovery %q at %v", body, time.Since(start))
		}
		turn := acpTurn{q: agentRequest{agyHome: home}, session: session}
		turn.answer.WriteString("完")
		if turn.nativeFinished(ctx, start) {
			t.Fatal("正文不完整")
		}
		turn.answer.WriteString("成")
		if turn.nativeFinished(ctx, time.Now()) {
			t.Fatal("误用了上一轮的回复")
		}
		for _, change := range []string{"status='CASCADE_RUN_STATUS_RUNNING'", "status='CASCADE_RUN_STATUS_IDLE',has_waiting_steps=1", "has_waiting_steps=0,step_count=240", "step_count=239,killed=1"} {
			if _, err := db.Exec("UPDATE conversation_summaries SET " + change); err != nil {
				t.Fatal(err)
			}
			if turn.nativeFinished(ctx, start) {
				t.Fatal("错误结束", change)
			}
		}
	})
}
