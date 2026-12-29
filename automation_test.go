package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"
)

func TestAutomationMissingHour(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 7, 12, 0, 0, 0, loc)
	a := automation{Frequency: "daily", Clock: "02:30"}
	want := time.Date(2026, 3, 9, 2, 30, 0, 0, loc)
	if got := time.UnixMilli(a.next(now)).In(loc); !got.Equal(want) {
		t.Fatalf("跳过不存在的钟点，得到 %v，期望 %v", got, want)
	}
	a.Frequency = "weekly"
	a.Weekday = int(time.Sunday)
	if got := time.UnixMilli(a.next(now)).In(loc); got != time.Date(2026, 3, 15, 2, 30, 0, 0, loc) {
		t.Fatal(got)
	}
}

func TestAutomationPromptLimit(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	b := loadAutomations(filepath.Join(dir, "history.json"), now)
	a := automation{Name: "日报", Project: "p", Lead: "Codex", Prompt: strings.Repeat("检", 5334), Clock: "09:30", Frequency: "daily"}
	save := func() error {
		return b.change(&automationCommand{Op: "save", Task: a}, now, map[string]string{"p": dir}, nil)
	}
	if save() == nil || len(b.Tasks) != 0 {
		t.Fatal("保存了无法发送的超长提示词")
	}
	a.Prompt = strings.Repeat("检", 5333) + "a"
	if err := save(); err != nil {
		t.Fatal(err)
	}
}

func TestAutomationCalendar(t *testing.T) {
	now := time.Date(2026, 12, 25, 9, 30, 0, 0, time.Local)
	for _, c := range []struct {
		freq  string
		days  int
		hours int
	}{{"daily", 1, 0}, {"weekly", 7, 0}, {"weekdays", 3, 0}, {"hourly", 0, 1}} {
		a := automation{Frequency: c.freq, Clock: "09:30", Weekday: 5}
		if got := a.next(now); got != now.AddDate(0, 0, c.days).Add(time.Duration(c.hours)*time.Hour).UnixMilli() {
			t.Fatal(c, time.UnixMilli(got))
		}
		a.Paused = true
		if a.next(now) != 0 {
			t.Fatal("暂停后仍有执行时间")
		}
	}
}

func TestAutomationSchedule(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "history.json")
	now := time.Date(2026, 12, 25, 9, 29, 0, 0, time.Local)
	b := loadAutomations(file, now)
	store := &chatStore{}
	p := &workspacePacket{State: workspaceState{dirs: map[string]string{"p": dir}}, Selected: 42}
	run := func(a *automation) error { return a.enqueue(now, store, p, true) }
	change := func(op string, a automation) error {
		return b.change(&automationCommand{Op: op, Task: a}, now, p.State.dirs, run)
	}
	a := automation{Name: "巡检", Project: "p", Lead: "Codex", Prompt: "检查项目", Frequency: "daily", Clock: "09:30", Session: 99}
	if err := change("save", a); err != nil {
		t.Fatal(err)
	}
	b = loadAutomations(file, now)
	if len(b.Tasks) != 1 || b.Tasks[0].Session != 0 || len(store.queue) != 0 {
		t.Fatal(b)
	}
	now = now.Add(time.Minute)
	for range 2 {
		if err := b.tick(now, run); err != nil {
			t.Fatal(err)
		}
	}
	a = b.Tasks[0]
	if len(store.queue) != 1 || store.queue[0].Write || store.queue[0].Project != "p" || store.queue[0].Prompt != "检查项目" || p.Selected != 42 || a.Session == 0 {
		t.Fatal(a, store.queue)
	}
	if change("run", a) == nil {
		t.Fatal("重复运行")
	}
	if err := change("pause", a); err != nil {
		t.Fatal(err)
	}
	now = now.AddDate(0, 0, 1)
	b = loadAutomations(file, now)
	if b.Tasks[0].Next != 0 || !b.Tasks[0].Paused {
		t.Fatal(b)
	}
	if err := change("resume", a); err != nil {
		t.Fatal(err)
	}
	if err := b.tick(now.AddDate(0, 0, 1).Add(time.Minute), func(*automation) error { t.Fatal("错过时刻不应补跑"); return nil }); err != nil {
		t.Fatal(err)
	}
	if err := change("delete", a); err != nil || len(b.Tasks) != 0 || store.find(a.Session) == nil {
		t.Fatal(b, err)
	}
}

func TestAutomationInvalid(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "history.json")
	now := time.Now()
	b := loadAutomations(file, now)
	a := automation{Name: "检查", Lead: "Codex", Prompt: "执行", Project: "missing", Clock: "09:30", Frequency: "daily"}
	if b.change(&automationCommand{Op: "save", Task: a}, now, nil, nil) == nil {
		t.Fatal("接受了不存在的项目")
	}
	if err := os.WriteFile(b.file, []byte("["), 0600); err != nil {
		t.Fatal(err)
	}
	b = loadAutomations(file, now)
	if b.change(&automationCommand{Op: "save", Task: a}, now, map[string]string{"missing": dir}, nil) == nil {
		t.Fatal("覆盖了损坏的数据")
	}
	if err := os.WriteFile(b.file, []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := b.change(&automationCommand{}, now, nil, nil); err != nil {
		t.Fatal("修复文件后重试仍然失败", err)
	}
}

func TestAutomationInspection(t *testing.T) {
	dir := worktreeFixture(t)
	writePreviewFixture(t, dir, "src/base.go", "pending")
	file := filepath.Join(t.TempDir(), "history.json")
	now := time.Now()
	book := loadAutomations(file, now)
	p := &workspacePacket{State: workspaceState{dirs: map[string]string{"p": dir}}, Selected: 42}
	store := &chatStore{items: []*chatSession{
		{ID: 1, Project: "p", Dir: dir, Title: "会话恢复", LastMessageAt: now.UnixMilli()},
		{ID: 2, Project: "other", Dir: dir, Title: "其他项目", LastMessageAt: now.UnixMilli()},
		{ID: 3, Project: "p", Dir: dir, Title: "过期标题", LastMessageAt: now.AddDate(0, 0, -9).UnixMilli()},
	}}
	run := func(a *automation) error { return a.enqueue(now, store, p, true) }
	p.Models = []codexModel{{Model: "m", AdditionalSpeedTiers: []string{"fast"}, SupportedReasoningEfforts: []struct{ ReasoningEffort string }{{"high"}}}}
	task := automation{Project: "p", Lead: "Codex", Model: "m", Effort: "high", FastTier: "priority", Name: "巡检", Inspection: true, Prompt: "检查草稿", Write: true, Clock: "22:00", Frequency: "manual"}
	if err := book.change(&automationCommand{Op: "inspect", Task: task}, now, p.State.dirs, run); err != nil {
		t.Fatal(err)
	}
	book = loadAutomations(file, now)
	if len(book.Tasks) != 1 || book.Tasks[0].Next != 0 || !book.Tasks[0].Inspection || len(store.queue) != 1 || p.Selected != 42 {
		t.Fatal(book)
	}
	q := store.queue[0]
	s := store.find(book.Tasks[0].Session)
	saved := book.Tasks[0]
	if q.Model != "m" || q.Effort != "high" || q.FastTier != "priority" || q.Permission != "auto" || q.Review || s.Automation == nil || s.Automation.Mode != "auto" || !s.Automation.Isolated || !s.Automation.Fast || saved.Model != q.Model || saved.Effort != q.Effort || saved.FastTier != q.FastTier {
		t.Fatal("任务设置未同步", saved, s.Automation)
	}
	if s.Parallel == nil || s.Parallel.Auto || s.Dir == dir || !q.Write || !strings.Contains(q.Prompt, "会话恢复") || strings.Contains(q.Prompt, "其他项目") || strings.Contains(q.Prompt, "过期标题") {
		t.Fatal(q.Prompt, s.Dir)
	}
	if data, err := os.ReadFile(filepath.Join(s.Dir, "src/base.go")); err != nil || string(data) != "pending" {
		t.Fatal(err, string(data))
	}
	if err := run(&book.Tasks[0]); err == nil {
		t.Fatal("重复启动")
	}
}

func TestAutomationModel(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "history.json")
	store, err := loadChats(file)
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	a := automation{Lead: "Codex", Project: "p", Name: "测试", Dir: dir, Model: "m", FastTier: "priority", Prompt: "检查", Frequency: "daily", Clock: "12:00"}
	p := &workspacePacket{State: workspaceState{dirs: map[string]string{"p": dir}}, Models: []codexModel{{Model: "m"}}}
	if err := a.enqueue(time.Now(), store, p, true); err == nil || len(store.queue) != 0 {
		t.Fatal("不支持 Fast 时仍入队")
	}
	a.Lead = "Claude Code"
	if a.validate() == nil {
		t.Fatal("跨 Agent 沿用 Fast")
	}
	a.Model, a.Effort, a.FastTier = "sonnet", "high", ""
	if err := a.enqueue(time.Now(), store, p, true); err != nil {
		t.Fatal(err)
	}
	q := store.queue[0]
	if q.ClaudeModel != "sonnet" || q.ClaudeEffort != "high" || q.Write || q.Review {
		t.Fatal("只读任务配置错误")
	}
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	store.db.Close()
	restored, err := loadChats(file)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.db.Close()
	s := restored.find(a.Session)
	if s == nil || s.Automation == nil || s.Automation.Mode != "read" || s.ClaudeModel != "sonnet" || s.ClaudeEffort != "high" {
		t.Fatal("重启丢失设置")
	}
}

func TestAutomationInspectionWait(t *testing.T) {
	now := time.Now().Truncate(time.Minute)
	book := loadAutomations(filepath.Join(t.TempDir(), "history.json"), now)
	book.Tasks = []automation{{Inspection: true, Frequency: "daily", Clock: "22:00", Next: now.UnixMilli()}}
	calls := 0
	run := func(a *automation) error {
		calls++
		if calls == 1 {
			return errInspectionBusy
		}
		return nil
	}
	for i := range 3 {
		if err := book.tick(now.Add(time.Duration(i)*time.Minute), run); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 2 || book.Tasks[0].Error != "" {
		t.Fatal(calls, book)
	}
}
