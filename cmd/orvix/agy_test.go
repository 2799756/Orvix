package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAgyProtocol(t *testing.T) {
	replies := strings.Join([]string{
		`{"id":1,"result":{}}`,
		`{"id":2,"result":{"sessionId":"original","configOptions":[{"id":"model","currentValue":"gemini"},{"id":"mode","currentValue":"default"}]}}`,
		`{"id":3,"result":{"configOptions":[{"id":"model","currentValue":"gemini"},{"id":"thought_level","currentValue":"high"},{"id":"mode","currentValue":"default"}]}}`,
		`{"method":"session/request_permission","id":66,"params":{}}`,
		`{"method":"session/update","params":{"sessionId":"original","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"先检查。"}}}}`,
		`{"method":"session/update","params":{"sessionId":"original","update":{"sessionUpdate":"tool_call","toolCallId":"check"}}}`,
		`{"method":"session/update","params":{"sessionId":"other","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"wrong"}}}}`,
		`{"method":"session/update","params":{"sessionId":"original","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"ok"},"_meta":{"antigravity":{"turnUsage":{"inputTokens":20,"outputTokens":9,"totalTokens":29}}}}}}`,
		`{"id":4,"result":{"stopReason":"end_turn"}}`,
	}, "\n")
	var sent bytes.Buffer
	req := codexTurnRequest{Thread: "original", Model: "gemini", Effort: "high", Prompt: "question"}
	got, err := agySession(newCodexConn(strings.NewReader(replies), &sent), req, "default")
	if err != nil || got.Text != "先检查。\n\nok" || got.Tokens == nil || got.Tokens.Total != 29 || got.ThreadID != "original" || !strings.Contains(sent.String(), "session/resume") || !strings.Contains(sent.String(), "cancelled") {
		t.Fatal(got, err, sent.String())
	}
	sent.Reset()
	_, err = agySession(newCodexConn(strings.NewReader(strings.Replace(replies, "original", "foreign", 1)), &sent), req, "default")
	if err == nil || strings.Contains(sent.String(), "session/prompt") {
		t.Fatal("wrong session accepted")
	}
}
func TestMobileSubprojectsAndAgy(t *testing.T) {
	got := make(chan codexTurnRequest, 1)
	env := newRemoteTestEnv(t, true, &stubTurnRunner{fn: func(_ context.Context, r codexTurnRequest) (codexTurnResult, error) {
		got <- r
		return codexTurnResult{Text: "ok"}, nil
	}})
	env.engine.cfg.Subprojects = true
	env.engine.cfg.AgyModels = "gemini-helium"
	env.srv.cfg = env.engine.cfg
	root := env.engine.project.Dir
	for _, name := range []string{"demo", ".hidden"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	cookie, csrf, _ := env.pairAndApprove(t, true)
	var b struct{ Projects []projectOption }
	if json.Unmarshal(env.call("GET", "/remote/v1/bootstrap", "", cookie, "").Body.Bytes(), &b) != nil || len(b.Projects) != 2 || b.Projects[1].Name != "demo" {
		t.Fatal(b)
	}
	m := env.srv.cfg.modelCatalog().Models
	if m[len(m)-1].Agent != "Antigravity" {
		t.Fatal(m)
	}
	post := func(project, key string) int {
		return env.call("POST", "/remote/v1/commands?project="+project, `{"action":"new","text":"x","requestId":"`+key+`"}`, cookie, csrf).Code
	}
	if post("bad", "a") != http.StatusConflict || post(b.Projects[1].ID, "b") != 200 || post(b.Projects[0].ID, "b") != 409 {
		t.Fatal("project authorization or deduplication")
	}
	select {
	case r := <-got:
		if r.Project.Dir != filepath.Join(root, "demo") {
			t.Fatal(r.Project.Dir)
		}
	case <-time.After(time.Second):
		t.Fatal("timeout")
	}
	if len(env.engine.SessionViews("")) != 0 || len(env.engine.projectViews("", b.Projects[1].ID)) != 1 {
		t.Fatal("project leakage")
	}
}
