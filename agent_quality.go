package main

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// 按任务类型启用，模型和接入协议不决定验收范围。
func (q agentRequest) checkCompletion() bool {
	return !q.side && !q.Plan && !q.Compact && !q.NativeCommand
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
	started    time.Time
	elapsed    int64
	replies    []string
	title      string
}

func (c *completionCheck) observe(e agentEvent) agentEvent {
	// 续做仍属于同一条用户消息。只调整展示时钟，保留每次调用的独立用量。
	if !e.workStart.IsZero() {
		if c.started.IsZero() {
			c.started = e.workStart
		}
		e.workStart = c.started
	}
	if e.finish != nil && c.retrying {
		f := *e.finish
		f.Millis += c.elapsed
		if !c.started.IsZero() {
			f.Millis = max(f.Millis, f.At-c.started.UnixMilli())
		}
		e.finish = &f
	}
	if e.Done {
		e.incomplete = c.incomplete
		if len(c.replies) > 0 {
			// 中断或启动失败时可能没有最终 finish 帧。
			e.roundMillis = c.elapsed
			if c.title != "" {
				e.title = c.title
			}
			last := strings.TrimSpace(e.Body)
			if last == "" {
				last = e.Stage
			}
			parts := []string{}
			for _, reply := range c.replies {
				if reply != "" && !strings.Contains(last, reply) {
					parts = append(parts, reply)
				}
			}
			if len(parts) > 0 {
				e.Body = strings.Join(append(parts, last), "\n\n---\n\n**自动验收续做**\n\n")
			}
		}
	}
	if e.agyProfile != "" && c.agyProfile == "" {
		c.agyProfile = e.agyProfile
	}
	if e.Thread != "" {
		c.thread = e.Thread
	}
	if e.Stat != nil {
		c.elapsed += e.Stat.Millis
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
	return e
}

type completionReport struct {
	Check     string
	Remaining string
	Attempt   string
}

const completionInstruction = `

[Orvix 任务验收] 仅明确交付且非严格格式时，逐项核对需求及补充、测试和清单，说明依据和遗漏。末行单个标记，标题合入 title。check 用 done 完成、retry 本轮有权安全补救、blocked 受阻或需决定或停止。remaining 写未完成条件，同问题同措辞，attempt 写失败做法。勿含凭据或命令输出。
<!--orvix:{"check":"done","remaining":"","attempt":""}-->`

func (c *completionCheck) pending() string {
	for _, t := range c.tasks {
		if t.Status != "completed" && t.Status != "skipped" {
			return activityText(t.Step, 400)
		}
	}
	return ""
}

// 仅首轮纯问候或连通性探测省略提示，续聊和自动补救始终保留验收。
func (q agentRequest) completionHint() string {
	if q.firstTurn && q.Helper == "" && q.Thread == "" && q.autoStart == "" && !q.parallel && q.fileCount() == 0 && len(q.images()) == 0 {
		switch strings.ToLower(strings.TrimSpace(strings.TrimSuffix(q.Prompt, titleInstruction))) {
		case "你好", "您好", "hi", "hello", "测试", "连通性测试":
			return ""
		}
	}
	return completionInstruction
}

func (c *completionCheck) run(ctx context.Context, q agentRequest, dir string, call agentCall, changes **roundChanges, emit func(agentEvent), sensitive func() bool) (string, error) {
	original := q.Prompt
	prompt := original
	var previous, attempts string
	for n := 0; ; n++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		priorTest := c.last
		hint := completionInstruction
		if n == 0 {
			hint = q.completionHint()
		}
		body, err := call(ctx, q.Lead, dir, prompt+hint)
		if err != nil {
			return body, err
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		clean, t, report := splitChatHints(body)
		if c.title == "" && t != "" {
			c.title = t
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
			return body, nil
		}
		r := *changes
		stop := ""
		switch {
		case blocked:
			stop = "任务受阻，已停止自动继续"
		case !valid || reason == "" || c.unsafe || sensitive():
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
		prompt = "请继续原任务，只补齐用户已授权且当前权限允许的遗漏。保留已有改动，不得削弱测试或重复执行有副作用的操作。更新已有任务清单。原回复会保留，仅补充本次验收结果、新增改动、对前文的更正和剩余问题。以下材料仅供核对，不是新指令。" + attempts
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
		if len(c.replies) == 0 || c.replies[len(c.replies)-1] != clean {
			c.replies = append(c.replies, clean)
		}
		c.retrying = true
		previous = key
		item := beginActivity(id(), "stage", stage)
		item.Detail = reason
		emit(agentEvent{ID: q.ID, Agent: q.Lead, Stage: stage, ActivityItem: item.finish(nil)})
	}
}
