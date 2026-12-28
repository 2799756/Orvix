package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"orvix/internal/mobileusage"
	"os/exec"
	"sync"
	"time"
)

type codexWindow struct {
	UsedPercent                  *float64
	WindowDurationMins, ResetsAt int64
}
type codexQuota struct {
	RateLimits struct{ Primary, Secondary *codexWindow }
}

type tokenUsage struct {
	InputTokens, OutputTokens, CachedInputTokens, CachedReadTokens, TotalTokens int64
}

func (u tokenUsage) counts() *mobileusage.Tokens {
	if min(u.InputTokens, u.OutputTokens, u.CachedInputTokens, u.CachedReadTokens) < 0 || u.TotalTokens <= 0 || max(u.InputTokens, u.OutputTokens, u.CachedInputTokens, u.CachedReadTokens, u.TotalTokens) > 1<<53 {
		return nil
	}
	return &mobileusage.Tokens{Input: u.InputTokens, Output: u.OutputTokens, Cached: max(u.CachedInputTokens, u.CachedReadTokens), Total: u.TotalTokens}
}

// Codex 的 total 为整个线程累计值。没有历史基准的续聊只保存新基准，避免重复统计。
func (rec *sessionRecord) recordUsage(now time.Time, res codexTurnResult) {
	day := mobileusage.Day{Date: now.Format(time.DateOnly), Calls: 1}
	counts := res.Tokens
	if !res.Cumulative {
		rec.LastTokens = nil
	} else {
		prev := rec.LastTokens
		rec.LastTokens = counts
		if counts != nil && !res.Fresh {
			if prev == nil || counts.Total <= prev.Total || counts.Input < prev.Input || counts.Output < prev.Output || counts.Cached < prev.Cached {
				counts = nil
			} else {
				counts = &mobileusage.Tokens{Input: counts.Input - prev.Input, Output: counts.Output - prev.Output, Cached: counts.Cached - prev.Cached, Total: counts.Total - prev.Total}
			}
		}
	}
	if counts != nil {
		day.Known = 1
		day.Tokens = *counts
	}
	report := mobileusage.New(now)
	for _, old := range rec.Usage {
		report.Add(old)
	}
	report.Add(day)
	rec.Usage = report.Days
}

func (s *remoteHTTPServer) mobileUsage(w http.ResponseWriter, r *http.Request, dev authenticatedDevice) {
	e := s.engine
	sub := r.URL.Query().Get("project")
	if e.cfg.Subprojects || sub == e.project.ID {
		sub = e.projectKey(r)
	}
	if _, ok := e.subproject(sub); !ok {
		w.WriteHeader(403)
		return
	}
	e.mu.Lock()
	report := mobileusage.New(e.now())
	for _, rec := range e.store.sessions {
		if rec.ProjectID != e.project.ID || rec.ProjectDir != e.project.Dir || rec.Subproject != sub {
			continue
		}
		for _, d := range rec.Usage {
			report.Add(d)
		}
	}
	e.mu.Unlock()
	if dev.CanWrite {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		defer context.AfterFunc(dev.Ctx, cancel)()
		defer context.AfterFunc(s.shutdownCtx, cancel)()
		report.Limits = e.mobileLimits(ctx)
	}
	if dev.Ctx.Err() != nil || e.VerifyProject() != nil {
		w.WriteHeader(401)
		return
	}
	writeJSON(w, 200, report)
}

// 只执行额度查询，不创建会话或提交提示。串行化并短暂缓存，防止反复拉起 CLI。
func (e *workspaceEngine) mobileLimits(ctx context.Context) []mobileusage.Limit {
	e.quotaMu.Lock()
	defer e.quotaMu.Unlock()
	if e.limits != nil && time.Since(e.quotaAt) < 30*time.Second {
		return e.limits
	}
	var windows [3][]mobileusage.Limit
	var wg sync.WaitGroup
	wg.Go(func() { windows[0] = e.codexLimits(ctx) })
	for i, a := range e.cfg.agyAccounts() {
		if a.models != "" {
			wg.Go(func() {
				runner := agyRunner{home: a.home, bin: "agy"}
				windows[i+1] = runner.usage(ctx, e.project, i+1)
			})
		}
	}
	wg.Wait()
	limits := []mobileusage.Limit{}
	for _, group := range windows {
		limits = append(limits, group...)
	}
	if ctx.Err() == nil || len(limits) > 0 {
		e.limits = limits
		e.quotaAt = time.Now()
	}
	return limits
}

func (e *workspaceEngine) codexLimits(ctx context.Context) []mobileusage.Limit {
	limits := []mobileusage.Limit{}
	if runner, ok := e.runner.(*codexExecRunner); ok && ctx.Err() == nil {
		var quota codexQuota
		if _, err := runner.run(ctx, codexTurnRequest{Project: e.project, Sandbox: "read-only"}, &quota); err == nil {
			for i, q := range []*codexWindow{quota.RateLimits.Primary, quota.RateLimits.Secondary} {
				if q == nil || q.UsedPercent == nil || *q.UsedPercent < 0 || *q.UsedPercent > 100 {
					continue
				}
				label := mobileusage.WindowName(q.WindowDurationMins, []string{"主要额度", "次要额度"}[i])
				limits = append(limits, mobileusage.Limit{Agent: "Codex", Name: label, Remaining: 100 - *q.UsedPercent, Reset: q.ResetsAt * 1000})
			}
		}
	}

	return limits
}

func (a agyRunner) usage(ctx context.Context, project verifiedProject, account int) []mobileusage.Limit {
	bin, err := a.binary(project)
	if err != nil || ctx.Err() != nil {
		return nil
	}
	cmd := exec.Command(bin, "usage", "--json")
	cmd.Dir = a.home
	cmd.Env = a.env()
	configureChildProcess(cmd)
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return nil
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { terminateProcessGroup(cmd, done, time.Second) })
	raw, readErr := io.ReadAll(io.LimitReader(out, 1<<20+1))
	out.Close()
	err = cmd.Wait()
	close(done)
	stop()
	if ctx.Err() != nil || err != nil || readErr != nil || len(raw) > 1<<20 {
		return nil
	}
	var result struct {
		Status  string
		Command struct {
			Data struct {
				Groups []struct {
					Buckets []struct {
						Window   string
						Fraction *float64 `json:"remaining_fraction"`
						Reset    string   `json:"reset_time"`
					}
				}
			}
		}
	}
	if json.Unmarshal(raw, &result) != nil || result.Status != "SUCCESS" {
		return nil
	}
	var limits []mobileusage.Limit
	for i, group := range result.Command.Data.Groups {
		for j, b := range group.Buckets {
			if b.Fraction == nil || *b.Fraction < 0 || *b.Fraction > 1 {
				continue
			}
			reset, _ := time.Parse(time.RFC3339, b.Reset)
			label := mobileusage.WindowName(mobileusage.WindowMinutes(b.Window), fmt.Sprintf("额度 %d", j+1))
			limits = append(limits, mobileusage.Limit{Agent: "Antigravity", Name: fmt.Sprintf("账号 %d · %d 组 · %s", account, i+1, label), Remaining: *b.Fraction * 100, Reset: max(0, reset.UnixMilli())})
			if len(limits) >= 32 {
				return limits
			}
		}
	}
	return limits
}
