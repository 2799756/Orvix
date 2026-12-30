package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAttachmentRepairAndEncoding(t *testing.T) {
	root := t.TempDir()
	f, err := saveResource(root, "a.txt", strings.NewReader("ABC123"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, f.ID), []byte("BAD123"), 0600); err != nil {
		t.Fatal(err)
	}
	for data, want := range map[string]string{"ABC123": "ABC123", "\xff\xfe\x2d\x4e\x87\x65": "中文", "\xd6\xd0\xce\xc4": "中文"} {
		f, err = saveResource(root, "a.txt", strings.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		set := attachmentSet{root: root, files: []uploadedFile{f}}
		got, e := set.read(t.Context(), json.RawMessage(`{"item":1}`))
		if e != nil || got != want {
			t.Errorf("%q %v", got, e)
		}
	}
}

func TestAttachmentMCPBounds(t *testing.T) {
	root := t.TempDir()
	f, e := saveResource(root, "a.log", strings.NewReader(strings.Repeat("abc\n", 50000)+"tail-marker"))
	if e != nil {
		t.Fatal(e)
	}
	for _, lead := range []string{"Codex", "Antigravity"} {
		q := agentRequest{Lead: lead}
		for range 80 {
			q.UploadedFiles = append(q.UploadedFiles, f)
		}
		store := chatStore{resourceDir: root}
		block, e := store.fileBlock(&q, root)
		if e != nil || strings.Count(block, f.ID) != 1 || !strings.Contains(block, "80 份") {
			t.Fatal(lead, e, len(block))
		}
		server := browserMCPServer{}
		ctx, cancel := context.WithCancel(t.Context())
		scope := &secretScope{readOnly: true, resources: q.resources, ctx: ctx}
		call := func(args string) (string, error) {
			result, err := server.callTool(context.WithValue(ctx, secretScopeKey{}, scope), "attachment_read", []byte(args))
			if err != nil {
				return "", err
			}
			return result["content"].([]map[string]any)[0]["text"].(string), nil
		}
		if _, e := call(`{"item":81}`); e == nil {
			t.Fatal("越界")
		}
		for i := 0; i < 15; i++ {
			_, e = call(`{"item":1,"raw":true}`)
			if e != nil {
				break
			}
		}
		if e == nil || !strings.Contains(e.Error(), "96 KiB") {
			t.Fatal(e)
		}
		if s, e := call(`{"item":1,"query":"tail-marker"}`); e != nil || !strings.Contains(s, "tail-marker") {
			t.Fatal(s, e)
		}
		cancel()
		if _, e := call(`{"item":1}`); e == nil {
			t.Fatal("结束后仍能读取")
		}
	}
}

func TestAttachmentEncodedPage(t *testing.T) {
	if _, err := extractedContent("pdftotext", []byte("\f \n\f")); err == nil || !strings.Contains(err.Error(), "OCR") {
		t.Fatal(err)
	}
	root := t.TempDir()
	f, err := saveResource(root, "long.txt", strings.NewReader(strings.Repeat("\xd6\xd0", 2000)+"END"))
	if err != nil {
		t.Fatal(err)
	}
	s := attachmentSet{root: root, files: []uploadedFile{f}}
	for _, args := range []string{`{"item":1,"query":"END"}`, `{"item":1,"offset":6000}`} {
		got, e := s.read(t.Context(), []byte(args))
		if e != nil || !strings.Contains(got, "END") {
			t.Fatal(got, e)
		}
	}
}

func TestAttachmentBatchSearch(t *testing.T) {
	root := t.TempDir()
	var fs []uploadedFile
	for _, code := range []string{"ERR_A1", "ERR_B2", "ERR_OLD"} {
		f, err := saveResource(root, code+".log", strings.NewReader(strings.Repeat("A", 100000)+" "+code+" 12:00"))
		if err != nil {
			t.Fatal(err)
		}
		fs = append(fs, f)
	}
	set := attachmentSet{root: root, current: 80, past: 1}
	for range 40 {
		set.files = append(set.files, fs[:2]...)
	}
	set.files = append(set.files, fs[2])
	result, err := set.readMCP(t.Context(), []byte(`{"query":"ERR_"}`))
	if err != nil || strings.Count(result, "ERR_") != 2 || !strings.Contains(result, "ERR_A1") || !strings.Contains(result, "ERR_B2") || len(result) > 200 {
		t.Fatal(result, err)
	}
	list, err := set.read(t.Context(), []byte("{}"))
	if err != nil || strings.Count(list, ".log") != 3 || !strings.Contains(list, "81 ") {
		t.Fatal(list, err)
	}
	extra, err := saveResource(root, "steer.log", strings.NewReader("ERR_NEW"))
	if err != nil {
		t.Fatal(err)
	}
	set.files = append(set.files, extra)
	got, err := set.readMCP(t.Context(), []byte(`{"query":"ERR_"}`))
	if err != nil || !strings.Contains(got, "附件 82") || strings.Contains(got, "ERR_OLD") {
		t.Fatal(got, err)
	}
	if _, err = set.readMCP(t.Context(), []byte(`{"query":"ERR_","offset":10}`)); err == nil {
		t.Fatal("批量搜索不能指定偏移")
	}
}

func TestAttachmentSheet(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, data := range map[string]string{
		"workbook.xml":            `<workbook><sheets><sheet name="季度" id="r2"/></sheets></workbook>`,
		"_rels/workbook.xml.rels": `<Relationships><Relationship Id="r2" Target="worksheets/sheet4.xml"/></Relationships>`,
		"sharedStrings.xml":       `<sst><si><t>销售</t></si></sst>`,
		"worksheets/sheet4.xml":   `<worksheet><sheetData><row><c r="B7" t="s"><v>0</v></c><c r="B9"><f>B8*3</f><v>15</v></c></row></sheetData></worksheet>`,
	} {
		w, _ := z.Create("xl/" + name)
		io.WriteString(w, data)
	}
	z.Close()
	out, err := archiveText(t.Context(), bytes.NewReader(b.Bytes()), int64(b.Len()), ".xlsx")
	for _, want := range []string{"季度", "B7", "销售", "B9", "B8*3", "15"} {
		if err != nil || !bytes.Contains(out, []byte(want)) {
			t.Fatalf("%s %v", out, err)
		}
	}
}

func TestAttachmentLifecycle(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "agent-sessions.json")
	root := resourceRoot(file)
	d := dashboard{app: &App{file: file}, port: "8080", sessionToken: "test"}
	request := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://127.0.0.1:8080/api/chat/attachment?"+path, strings.NewReader(body))
		req.Header.Set("Origin", "http://127.0.0.1:8080")
		req.Header.Set("X-Orvix-Token", "test")
		if method == "GET" {
			req.Header.Set("Range", "bytes=0-2")
		}
		out := httptest.NewRecorder()
		d.ServeHTTP(out, req)
		return out
	}
	data := strings.Repeat("A", 110000) + "报错字段"
	var fs []uploadedFile
	for i := range 4 {
		out := request("POST", fmt.Sprintf("name=%d.log", i), data)
		var f uploadedFile
		if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &f) != nil || f.ID == "" || f.Text != "" {
			t.Fatal(out.Code, out.Body.String())
		}
		fs = append(fs, f)
	}
	if fs[0].ID != fs[3].ID {
		t.Fatal("存储未复用")
	}
	if out := request("GET", "id="+fs[0].ID, ""); out.Code != 206 || out.Body.String() != "AAA" {
		t.Fatal(out.Code)
	}
	if request("GET", "id=../settings", "").Code == 200 || request("POST", "name=.env", "x").Code == 200 {
		t.Fatal("非法引用")
	}
	store := &chatStore{file: file}
	q := agentRequest{Project: "p", Lead: "Codex", UploadedFiles: fs}
	if e := store.handle(chatCommand{Action: "send", ID: 1, Request: q}, map[string]string{"p": dir}); e != nil {
		t.Fatal(e)
	}
	turn := store.queue[0]
	wire, _ := json.Marshal(codexInput(turn.Prompt, nil))
	if len(wire) > 4096 || bytes.Contains(wire, []byte("报错字段")) {
		t.Fatal("初始请求包含附件", len(wire))
	}
	read := func(args string) string {
		v, e := turn.resources.read(t.Context(), []byte(args))
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	if !strings.Contains(read(`{"item":1}`), "next=2000") || !strings.Contains(read(`{"item":2,"query":"报错字段"}`), "@110000") || !strings.Contains(read(`{"item":3,"offset":110000}`), "报错字段") {
		t.Fatal("分页或搜索异常")
	}
	if _, err := turn.resources.read(t.Context(), []byte(`{"item":5}`)); err == nil {
		t.Fatal("读取越界")
	}
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	store.db.Close()
	loaded, err := loadChats(file)
	if err != nil {
		t.Fatal(err)
	}
	defer loaded.db.Close()
	s := loaded.find(1)
	if s == nil {
		t.Fatal("会话未恢复")
	}
	if err = loaded.ensureBody(s); err != nil {
		t.Fatal(err)
	}
	if s.Messages[0].Body != "" {
		t.Fatal("纯附件消息重载后不应添加正文")
	}
	if s.Messages[0].UploadedFiles[0].ID != fs[0].ID || s.Messages[0].UploadedFiles[0].Text != "" {
		t.Fatal("重启后附件丢失")
	}
	next := agentRequest{Lead: "Claude Code", Prompt: "继续"}
	loaded.includePastFiles(s, &next)
	if next.resources == nil || len(next.resources.files) != 1 {
		t.Fatal("历史附件没有授权")
	}
	orphan, err := saveResource(root, "unused.txt", strings.NewReader("orphan"))
	if err != nil {
		t.Fatal(err)
	}
	if err = collectResources(file, loaded.db, time.Now().Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(root, orphan.ID)); !os.IsNotExist(err) {
		t.Fatal("未清理")
	}
	if _, err = os.Stat(filepath.Join(root, fs[0].ID)); err != nil {
		t.Fatal("误删")
	}
	if err = os.Remove(filepath.Join(root, fs[0].ID)); err != nil {
		t.Fatal(err)
	}
	if _, err = loaded.fileBlock(&q, dir); err == nil {
		t.Fatal("缺失文件未报错")
	}
}

func TestAttachmentArchive(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, _ := z.Create("word/document.xml")
	io.WriteString(w, "<p>可见文字</p>")
	z.Close()
	data, err := archiveText(t.Context(), bytes.NewReader(b.Bytes()), int64(b.Len()), ".docx")
	if err != nil || !bytes.Contains(data, []byte("可见文字")) {
		t.Fatal(err)
	}
}

func TestAttachmentRelay(t *testing.T) {
	root := t.TempDir()
	f, err := saveResource(root, "note.txt", strings.NewReader("attachment-result"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"responses", "messages", "chat"} {
		t.Run(p, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				raw, _ := io.ReadAll(r.Body)
				if !bytes.Contains(raw, []byte("attachment_read")) || bytes.Contains(raw, []byte(f.ID)) {
					t.Error("工具或引用异常")
				}
				if calls == 1 {
					if bytes.Contains(raw, []byte("attachment-result")) {
						t.Error("首轮泄露")
					}
					switch p {
					case "responses":
						io.WriteString(w, `{"output":[{"type":"function_call","call_id":"a","name":"attachment_read","arguments":"{\"item\":1}"}]}`)
					case "messages":
						io.WriteString(w, `{"content":[{"type":"tool_use","id":"a","name":"attachment_read","input":{"item":1}}]}`)
					default:
						io.WriteString(w, `{"choices":[{"message":{"tool_calls":[{"id":"a","function":{"name":"attachment_read","arguments":"{\"item\":1}"}},{"id":"b","function":{"name":"attachment_read","arguments":"{}"}}]}}]}`)
					}
					return
				}
				if p == "chat" && !bytes.Contains(raw, []byte("note.txt")) {
					t.Error("同轮第二项附件工具结果缺失")
				}
				if !bytes.Contains(raw, []byte("attachment-result")) {
					t.Error("缺少读取结果")
				}
				io.WriteString(w, `{"output":[{"content":[{"type":"output_text","text":"ok"}]}],"content":[{"type":"text","text":"ok"}],"choices":[{"message":{"content":"ok"}}]}`)
			}))
			defer srv.Close()
			a := relayAccount{relayInfo: relayInfo{ID: "a", Base: srv.URL, Name: "a", Protocol: p, Model: "a"}, Key: "test", resources: &attachmentSet{root: root, files: []uploadedFile{f}}}
			result, e := a.turn(t.Context(), "test", &callStat{Stage: "回答"})
			if e != nil || result != "ok" || calls != 2 {
				t.Fatal(e, calls, result)
			}
		})
	}
}

func TestAttachmentFallback(t *testing.T) {
	root := t.TempDir()
	f, err := saveResource(root, "a.txt", strings.NewReader("首段"+strings.Repeat("正文", 5000)+"绝不带出"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if bytes.Contains(data, []byte(`"tools":`)) {
			http.Error(w, "tools are not supported", 400)
			return
		}
		if !bytes.Contains(data, []byte("有限摘录")) || !bytes.Contains(data, []byte("首段")) || bytes.Contains(data, []byte("绝不带出")) {
			t.Error("降级范围错误")
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer srv.Close()
	a := relayAccount{relayInfo: relayInfo{ID: "a", Base: srv.URL, Name: "a", Protocol: "chat", Model: "a"}, Key: "test", resources: &attachmentSet{root: root, files: []uploadedFile{f}, current: 1}}
	if res, err := a.turn(t.Context(), "问题", &callStat{Stage: "回答"}); err != nil || res != "ok" {
		t.Fatal(res, err)
	}
	t.Setenv("PATH", t.TempDir())
	if _, e := extractResource(t.Context(), strings.NewReader(""), "pdftotext"); e == nil || !strings.Contains(e.Error(), "未安装") {
		t.Fatal(e)
	}
}

func TestAttachmentCompaction(t *testing.T) {
	const frames = `{"id":1,"result":{}}
{"id":4,"result":{"config":{}}}
{"id":2,"result":{"thread":{"id":"a"},"sandbox":{"type":"readOnly"}}}
{"id":3,"result":{"turn":{"id":"t"}}}
{"method":"thread/tokenUsage/updated","params":{"threadId":"a","turnId":"t","tokenUsage":{"last":{"totalTokens":289334},"modelContextWindow":258400}}}
{"method":"item/completed","params":{"threadId":"a","turnId":"t","item":{"type":"contextCompaction","id":"c"}}}
{"method":"thread/tokenUsage/updated","params":{"threadId":"a","turnId":"t","tokenUsage":{"last":{"totalTokens":32445},"modelContextWindow":258400}}}
{"method":"item/completed","params":{"threadId":"a","turnId":"t","item":{"type":"agentMessage","id":"z","phase":"final_answer","text":"完成"}}}
{"method":"turn/completed","params":{"threadId":"a","turn":{"id":"t","status":"completed"}}}
`
	var got *compactRecord
	_, err := codexTurn(t.Context(), strings.NewReader(frames), io.Discard, agentRequest{ID: 1}, t.TempDir(), "test", nil, func(e agentEvent) {
		if e.autoCompact != nil {
			got = e.autoCompact
		}
	})
	if err != nil || got == nil || got.Before != 289334 || got.After != 32445 || got.Window != 258400 {
		t.Fatal(err, got)
	}
}

func TestAttachmentRemoveSnapshot(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "agent-sessions.json")
	src := &chatSession{ID: 4, Project: "p", Dir: dir, Status: "已完成", Lead: "Codex"}
	dst := &chatSession{ID: 5, Project: "p", Dir: dir, Status: "已完成", Lead: "Codex", Messages: []chatMessage{{User: true, Label: "你 · 附件 会话-4、会话-40", Body: "保留", UploadedFiles: []uploadedFile{{Source: 4, Name: "会话-4"}, {Name: "other.txt"}}}}}
	store := &chatStore{file: file, items: []*chatSession{src, dst}}
	if e := store.save(); e != nil {
		t.Fatal(e)
	}
	defer store.db.Close()
	owners, e := snapshotOwners(store.db, 4)
	if e != nil || len(owners) != 1 || owners[0] != 5 {
		t.Fatal(e, owners)
	}
	if e := store.deleteWithSnapshots(src, chatCommand{SnapshotOwners: []int{6}}); e == nil || store.find(4) == nil {
		t.Fatal("范围过期仍删除")
	}
	if e := store.deleteWithSnapshots(src, chatCommand{SnapshotOwners: owners}); e != nil {
		t.Fatal(e)
	}
	if e := store.save(); e != nil {
		t.Fatal(e)
	}
	dst.Messages = nil
	dst.lazy = true
	if e := store.ensureBody(dst); e != nil {
		t.Fatal(e)
	}
	if dst.Messages[0].Label != "你 · 附件 已移除的对话引用、会话-40" || dst.Messages[0].Body != "保留" || len(dst.Messages[0].UploadedFiles) != 1 || dst.Messages[0].UploadedFiles[0].Name != "other.txt" {
		t.Fatal("影响其他内容")
	}
}

func TestAttachmentAudio(t *testing.T) {
	root := t.TempDir()
	f, e := saveResource(root, "clip.wav", strings.NewReader("RIFF1234WAVE"))
	if e != nil {
		t.Fatal(e)
	}
	q := agentRequest{UploadedFiles: []uploadedFile{f}, resources: &attachmentSet{root: root}}
	if len(q.audioInput()) != 0 {
		t.Fatal("无模型能力声明")
	}
	q.nativeAudio = true
	if len(q.audioInput()) != 1 {
		t.Fatal("无法发送音频")
	}
	q.UploadedFiles[0].Size = 50 << 20
	if len(q.audioInput()) != 0 {
		t.Fatal("未限制音频")
	}
}
