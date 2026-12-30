package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestSideChatIsolation(t *testing.T) {
	for _, cancelled := range []bool{false, true} {
		func() {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				data, _ := io.ReadAll(r.Body)
				for _, want := range []string{"主提问", "主回复", "生成中", "侧聊上文", "继续提问"} {
					if !strings.Contains(string(data), want) {
						t.Errorf("缺少 %s", want)
					}
				}
				if strings.Contains(string(data), "内部错误") {
					t.Error("包含非上下文消息")
				}
				if cancelled {
					cancel()
					<-r.Context().Done()
					return
				}
				io.WriteString(w, `{"output":[{"content":[{"type":"output_text","text":"仅侧聊回复"}]}]}`)
			}))
			defer srv.Close()
			dir := t.TempDir()
			s := &chatSession{ID: 3, Project: "p", Dir: dir, Lead: "API", RelayID: "r", Status: "进行中", Partial: "生成中", Messages: []chatMessage{{Context: true, User: true, Body: "主提问"}, {Context: true, Body: "主回复"}, {Body: "内部错误"}}}
			main := &agentJob{project: "p", dir: dir, cancel: func() { t.Error("主任务被取消") }}
			store := &chatStore{items: []*chatSession{s}, jobs: agentSessions{3: main}, relays: []relayAccount{{relayInfo: relayInfo{ID: "r", Name: "test", Base: srv.URL, Model: "demo", Protocol: "responses"}, Key: "test"}}}
			p := &workspacePacket{State: workspaceState{dirs: map[string]string{"p": dir}}}
			callbacks := make(chan func(), 16)
			dispatch := func(f func()) { callbacks <- f }
			c := &sideRequest{ID: 3, Project: "p", Question: "继续提问", History: []sideTurn{{"上一问", "侧聊上文"}}, ctx: ctx, reply: make(chan sideResult, 1)}
			if err := c.start(store, p, "", dispatch); err != nil {
				t.Fatal(err)
			}
			if err := c.start(store, p, "", dispatch); err == nil {
				t.Fatal("重复提交")
			}
			store.reconcile(p.State.dirs)
			timeout := time.After(5 * time.Second)
			for {
				select {
				case f := <-callbacks:
					f()
				case res := <-c.reply:
					if cancelled && res.err == nil || !cancelled && (res.err != nil || res.Answer != "仅侧聊回复") {
						t.Fatalf("返回异常 %+v", res)
					}
					if len(store.jobs) != 1 || store.jobs[3] != main || len(s.Messages) != 3 || s.Partial != "生成中" || s.Status != "进行中" {
						t.Fatal("主任务状态被改动")
					}
					return
				case <-timeout:
					cancel()
					t.Fatal("侧聊超时")
				}
			}
		}()
	}
}

func TestSideChatContextBound(t *testing.T) {
	long := strings.Repeat("长文本", 30000)
	s := &chatSession{Partial: long, Messages: []chatMessage{{Context: true, Body: long}, {Context: true, User: true, Body: "最新问题"}}}
	c := sideRequest{Question: "我的问题", History: []sideTurn{{long, long}}}
	got := c.prompt(s)
	if !utf8.ValidString(got) || len(got) > 128<<10 || !strings.Contains(got, "最新问题") || !strings.HasSuffix(got, "我的问题") {
		t.Fatal("上下文截断错误")
	}
}
