package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"orvix/internal/mobileusage"
	"time"
)

// 远程端直接读取长期统计，避免切换桌面用量页或发送会话、模型与账号标识。
func (d *dashboard) remoteUsage(ctx context.Context, scope remoteScope, execute bool) (mobileusage.Report, error) {
	now := time.Now()
	report := mobileusage.New(now)
	d.mu.Lock()
	db := d.history
	dir, _ := d.latest.State.remoteConversation(scope.ID)
	d.mu.Unlock()
	if dir == "" || dir != scope.Dir {
		return report, errRemoteSessionChanged
	}
	if db != nil {
		rows, err := db.QueryContext(ctx, "SELECT data FROM daily_usage WHERE project=? AND day BETWEEN ? AND ?", scope.ID, now.AddDate(0, 0, -6).Format(time.DateOnly), now.Format(time.DateOnly))
		failure := errors.New("项目用量暂不可用")
		if err != nil {
			return report, failure
		}
		defer rows.Close()
		for rows.Next() {
			var raw []byte
			var b dailyBucket
			if rows.Scan(&raw) != nil || json.Unmarshal(raw, &b) != nil || b.Project != scope.ID {
				return report, failure
			}
			report.Add(mobileusage.Day{Date: b.Date, Calls: b.Calls, Known: b.Known, Tokens: mobileusage.Tokens{Input: b.Input, Output: b.Output, Cached: b.Cache, Total: b.Total}})
		}
		if rows.Err() != nil {
			return report, failure
		}
	}
	if execute {
		report.Limits = d.mobileLimits(ctx)
	}
	return report, nil
}

// 只附加当前启用的 Codex 实例缓存，按账号序号区分，不传递实例名或服务端返回的原始标签。
func (p *workspacePacket) mobileQuotaSnapshot() []mobileusage.Limit {
	limits := []mobileusage.Limit{}
	add := func(windows []allowance, account int) {
		for i, q := range windows {
			if q.Agent != "Codex" && q.Agent != "Antigravity" || q.Remaining < 0 || q.Remaining > 100 {
				continue
			}
			label := mobileusage.WindowName(q.WindowMins, fmt.Sprintf("额度 %d", i+1))
			if q.Agent == "Codex" && len(p.Profiles) > 1 {
				label = fmt.Sprintf("账号 %d · %s", account, label)
			}
			limits = append(limits, mobileusage.Limit{Agent: q.Agent, Name: label, Remaining: q.Remaining, Reset: q.Reset})
		}
	}
	add(p.Limits, 1)
	for i, name := range p.Profiles {
		if i > 0 {
			add(p.ProfileLimits[name], i+1)
		}
	}
	return limits
}

// 复用工作台的异步额度查询和结果缓存。多台设备同时查看时只发一次刷新命令。
func (d *dashboard) mobileLimits(ctx context.Context) []mobileusage.Limit {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.window == nil {
		return d.latest.mobileQuotaSnapshot()
	}
	now := time.Now()
	if now.Sub(d.lastMobileQuota) >= 30*time.Second {
		select {
		case d.window.commands <- chatCommand{Action: "refreshUsage"}:
			d.lastMobileQuota = now
		default:
			return d.latest.mobileQuotaSnapshot()
		}
	} else if !d.latest.QuotaStatus["Codex"].Checking && !d.latest.QuotaStatus["Antigravity"].Checking {
		return d.latest.mobileQuotaSnapshot()
	}
	changes := make(chan struct{}, 1)
	if d.remoteChanges == nil {
		d.remoteChanges = map[chan struct{}]bool{}
	}
	d.remoteChanges[changes] = true
	defer delete(d.remoteChanges, changes)
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	for {
		d.mu.Unlock()
		select {
		case <-ctx.Done():
			d.mu.Lock()
			return nil
		case <-timer.C:
			d.mu.Lock()
			return d.latest.mobileQuotaSnapshot()
		case <-changes:
			d.mu.Lock()
			if !d.latest.QuotaStatus["Codex"].Checking && !d.latest.QuotaStatus["Antigravity"].Checking {
				return d.latest.mobileQuotaSnapshot()
			}
		}
	}
}
