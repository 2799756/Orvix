package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

const stopResumeFragment = "已收到的半段正文"

// TestLocalCodexStopResume 用独立配置将真实 Codex 的 Responses 流量指向本地模拟服务。
func TestLocalCodexStopResume(t *testing.T) {
	if os.Getenv("ORVIX_TEST_CODEX") != "1" {
		t.Skip("仅显式验证本地 Codex")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	var requests atomic.Int32

	home := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/responses" {
			http.NotFound(w, r)
			return
		}
		io.Copy(io.Discard, io.LimitReader(r.Body, 4<<20))
		n := requests.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(kind string, fields rpcFields) {
			fields["type"] = kind
			b, _ := json.Marshal(fields)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, b)
		}
		msg := fmt.Sprintf("msg_%d", n)
		resp := fmt.Sprintf("resp_%d", n)
		send("response.created", rpcFields{"response": rpcFields{"id": resp, "status": "in_progress"}})
		item := rpcFields{"type": "message", "role": "assistant", "id": msg, "content": []any{}, "phase": "final_answer"}
		send("response.output_item.added", rpcFields{"item": item, "output_index": 0})
		text := fmt.Sprintf("reply %d", n)
		if n == 3 {
			text = stopResumeFragment
		}
		send("response.output_text.delta", rpcFields{"item_id": msg, "output_index": 0, "content_index": 0, "delta": text})
		if n == 3 {
			w.(http.Flusher).Flush()
			select {
			case <-ctx.Done():
			case <-r.Context().Done():
			}
			return
		}
		item["content"] = []rpcFields{{"type": "output_text", "text": text}}
		send("response.output_item.done", rpcFields{"item": item, "output_index": 0})
		send("response.completed", rpcFields{"response": rpcFields{"id": resp, "status": "completed", "output": []any{item}}})
	}))
	t.Cleanup(server.Close)
	config := fmt.Sprintf(`model = "gpt-6.1-sol"
model_provider = "loopback"
cli_auth_credentials_store = "file"
[model_providers.loopback]
name = "loopback"
base_url = "%s/v1"
wire_api = "responses"
request_max_retries = 0
stream_max_retries = 0
`, server.URL)
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}

	checkLocalStopResume(t, ctx, "Codex", home, &requests)
}

// checkLocalStopResume 通过工作台调度连续四轮，第三轮中途停止，重载后只执行新请求。
func checkLocalStopResume(t *testing.T, ctx context.Context, lead, home string, requests *atomic.Int32) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "agent-sessions.json")
	dirs := map[string]string{"p": t.TempDir()}
	st := &chatStore{file: file, jobs: agentSessions{}}
	defer func() {
		for _, job := range st.jobs {
			job.cancel()
		}
		if p := takeAgent(1); p != nil {
			p.cancel()
			<-p.done
		}
		if st.db != nil {
			st.db.Close()
		}
	}()
	calls := make(chan func(), 128)
	var thread string
	for n := 1; n <= 4; n++ {
		q := agentRequest{Project: "p", Lead: lead, Prompt: fmt.Sprintf("message %d", n)}
		if lead == "Codex" {
			q.Model = "gpt-6.1-sol"
		}
		if err := st.handle(chatCommand{ID: 1, Action: "send", SendID: int64(n), Request: q}, dirs); err != nil {
			t.Fatal(err)
		}
		st.schedule(dirs, func(req agentRequest, dir string) error {
			if lead == "Codex" {
				req.codex = agentProfile{Name: "local", Home: home}
			}
			return st.jobs.start(req, dir, func(f func()) { calls <- f }, st.update)
		})
		s := st.find(1)
		stopped := false
		for len(st.jobs) > 0 {
			select {
			case <-ctx.Done():
				t.Fatalf("第 %d 轮超时", n)
			case f := <-calls:
				f()
			}
			if n == 3 && !stopped && s.Partial == stopResumeFragment {
				st.stop(s)
				stopped = true
			}
		}
		if n == 1 {
			thread = s.Thread
		}
		if thread == "" || s.Thread != thread || len(s.Messages) != 2*n || requests.Load() != int32(n) {
			t.Fatalf("第 %d 轮线程、消息数量或调用次数异常，状态 %s，消息 %d，请求 %d", n, s.Status, len(s.Messages), requests.Load())
		}
		if n != 3 {
			if s.Status != "已完成" || s.Messages[2*n-1].Body != fmt.Sprintf("reply %d", n) {
				t.Fatalf("第 %d 轮回复异常", n)
			}
			continue
		}
		if !stopped || s.Status != "已停止" {
			t.Fatal("未在收到正文后停止")
		}
		if err := st.save(); err != nil {
			t.Fatal(err)
		}
		st.db.Close()
		loaded, err := loadChats(file)
		if err != nil {
			t.Fatal(err)
		}
		st = loaded
		rows := st.snapshot(dirs, 1)
		if len(rows) != 1 || len(rows[0].Messages) != 6 || rows[0].Messages[5].InterruptedText != stopResumeFragment || rows[0].Messages[5].Context {
			t.Fatal("重载后残稿缺失或误入上下文")
		}
	}
}
