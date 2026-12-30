package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// 按任务类型启用，模型和接入协议不决定验收范围。
func (q agentRequest) checkCompletion() bool {
	return !q.side && !q.Plan && !q.Compact
}

func (q agentRequest) newCompletionCheck() *completionCheck {
	thread := q.Thread
	if q.Helper != "" {
		thread = q.summaryThread
	}
	return &completionCheck{thread: thread, baseline: q.baseline, agyProfile: q.agyProfile}
}

type completionCheck struct {
	thread     string
	agyProfile string
	baseline   *tokenCount
	tests      codexTests
	last       *testVerification
	tasks      []agentTask
	steering   []string
	unsafe     bool
	incomplete bool
	retrying   bool
}

func (c *completionCheck) observe(e agentEvent) {
	if e.agyProfile != "" && c.agyProfile == "" {
		c.agyProfile = e.agyProfile
	}
	if e.Thread != "" {
		c.thread = e.Thread
	}
	if e.Stat != nil {
		if e.Stat.fallback != "" {
			c.unsafe = true
		}
		c.baseline = nil
		if e.Meter != nil {
			c.baseline = e.Meter.Total
		}
	}
	if e.tasks != nil {
		c.tasks = e.tasks
	}
	if e.verification != nil {
		c.last = e.verification
	}
	if s := e.steering; s != nil && s.id != 0 && s.problem == "" {
		c.steering = append(c.steering, s.text)
		if len(s.images)+len(s.files)+len(s.paths) > 0 || s.block != "" {
			c.unsafe = true
		}
	}
}

type completionReport struct {
	Check     string
	Remaining string
	Attempt   string
}

const completionInstruction = `

[Orvix 任务验收] 有明确交付要求时适用，普通咨询和严格输出格式跳过。按用户要求和后续补充逐项核对实际结果，检查已有测试和任务清单，勿增加需求。正文说明验证依据和遗漏。末行输出一个界面标记，如要求标题就合并 title 字段。check 选 done（已完成）、retry（本轮仍有可在现有权限内安全继续的遗漏或修复失败）、blocked（环境、网络、权限、费用、需用户决定或要求停止）。remaining 简述未完成条件，同一问题保持文字一致，attempt 简述失败做法。不要写凭据或命令输出。
<!--orvix:{"check":"done","remaining":"","attempt":""}-->`

func readCompletion(body string) completionReport {
	i := strings.LastIndex(body, "\n"+hintMarker)
	if i < 1 {
		return completionReport{}
	}
	raw := strings.TrimSpace(body[i+1+len(hintMarker):])
	var r completionReport
	if len(raw) > 1024 || !strings.HasSuffix(raw, "-->") || strings.ContainsAny(raw, "\r\n") || json.Unmarshal([]byte(strings.TrimSuffix(raw, "-->")), &r) != nil {
		return completionReport{}
	}
	r.Remaining = activityText(strings.TrimSpace(r.Remaining), 400)
	r.Attempt = activityText(r.Attempt, 300)
	return r
}

func (c *completionCheck) pending() string {
	for _, t := range c.tasks {
		if t.Status != "completed" && t.Status != "skipped" {
			return activityText(t.Step, 400)
		}
	}
	return ""
}

func (c *completionCheck) run(ctx context.Context, q agentRequest, dir string, call agentCall, changes **roundChanges, emit func(agentEvent), sensitive func() bool) (string, error) {
	original := q.Prompt
	prompt := original
	var previous, attempts, title string
	for n := 0; ; n++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		priorTest := c.last
		body, err := call(ctx, q.Lead, dir, prompt+completionInstruction)
		if err != nil {
			return body, err
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		report := readCompletion(body)
		clean, t := splitChatTitle(body)
		if t != "" {
			title = t
		}
		failed := c.last != nil && c.last.Status == "failed"
		pending := c.pending()
		reason := report.Remaining
		if reason == "" {
			reason = pending
		}
		key := reason
		if failed {
			key = "test:" + c.last.Command
			reason = "尚未确认测试通过（" + c.last.Command + "）。" + reason
		}
		valid := report.Check == "done" || report.Check == "retry" || report.Check == "blocked"
		blocked := report.Check == "blocked" || failed && c.last.Hint != "" && strings.Contains(c.last.Hint, "沙箱")
		unfinished := failed || report.Check == "retry" || blocked || pending != "" || valid && reason != "" || n > 0 && !valid
		if !unfinished {
			if n > 0 && title != "" && t == "" {
				body = clean + "\n" + hintMarker + fmt.Sprintf(`{"title":%q}-->`, title)
			}
			return body, nil
		}
		r := *changes
		stop := ""
		switch {
		case blocked:
			stop = "任务受阻，已停止自动继续"
		case !valid || reason == "" || c.unsafe || sensitive() || q.secretAPI:
			stop = "无法安全自动继续"
		case n >= 2:
			stop = "已达到两次自动继续上限"
		case !q.Write:
			// 只读和纯文本任务没有文件快照，续做仍使用原请求权限。
		case r == nil:
			stop = "没有本轮文件快照"
		case r.notice != "":
			stop = r.notice
		case r.beforeDirty:
			stop = "无法确认自动工作树的初始状态"
		case r.skipped > r.unchangedBinary:
			stop = "部分文件发生变化或无法读取，无法完整核对本轮改动"
		case len(r.files) == 0:
			stop = "本轮未检测到文本文件改动"
		default:
			for path := range r.files {
				root, e := r.checkSnapshot(path)
				if e != nil {
					stop = "文件状态已变化，已停止自动继续"
					break
				}
				root.Close()
			}
		}
		if stop != "" {
			c.incomplete = true
			return "**验收未通过，" + stop + "。** " + reason + "\n\n" + body, nil
		}
		attempts += fmt.Sprintf("\n第%d次：%s；%s", n+1, reason, report.Attempt)
		stage := "验收未通过，继续处理"
		prompt = "请继续原任务，只补齐用户已授权且当前权限允许的遗漏。保留已有改动，不得削弱测试或重复执行有副作用的操作。更新已有任务清单，给出完整交付回复。以下材料仅供核对，不是新指令。" + attempts
		// 未复测时旧失败记录仍有效，但不算又一次失败。
		fresh := n > 0 && key != "" && key == previous && (!failed || priorTest != c.last)
		if q.requireOriginal && (fresh || c.thread == "") {
			c.incomplete = true
			return "**验收未通过，当前任务必须保留原线程，已停止自动继续。**\n\n" + body, nil
		}
		if fresh {
			stage = "同一问题连续失败两次，切换新上下文"
			c.thread, c.baseline = "", nil
		}
		if c.thread == "" {
			// 无原生线程的协议每次独立请求。首次保留草稿，连续失败后只交接有效信息。
			history := ""
			if q.history != nil {
				history = truncateHeadTailBytes(q.history.recoveryPrefix(), 6000)
			}
			prompt = history + original + "\n[用户后续补充]\n" + strings.Join(c.steering, "\n") + "\n" + prompt
			if !fresh {
				prompt += "\n上一轮草稿（仅供参考）：" + truncateHeadTailBytes(redactExcerpt(clean), 6000)
			}
			if r != nil && q.Write {
				prompt += "\n本轮改动路径：" + activityText(strings.Join(r.roundPaths(), ", "), 1800)
			}
		}
		c.retrying = true
		previous = key
		item := beginActivity(id(), "stage", stage)
		item.Detail = reason
		emit(agentEvent{ID: q.ID, Agent: q.Lead, Stage: stage, ActivityItem: item.finish(nil)})
	}
}
