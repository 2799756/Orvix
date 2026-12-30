package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type browserTarget struct {
	Name string `json:"name"`
	Role string `json:"role,omitempty"`
	Row  string `json:"row,omitempty"`
}

func (t *browserTarget) validate(ref, selector string, xy bool) error {
	if t == nil {
		return nil
	}
	if strings.TrimSpace(t.Name) == "" || ref != "" || selector != "" || xy {
		return fmt.Errorf("target 需要唯一的控件名称，不能与编号、选择器或坐标混用")
	}
	return nil
}

type browserStep struct {
	Op       string         `json:"op"`
	Target   *browserTarget `json:"target"`
	Selector string         `json:"selector"`
	Ref      string         `json:"ref"`
	Text     *string        `json:"text"`
	Clear    bool           `json:"clear"`
	Key      string         `json:"key"`
	Hidden   bool           `json:"hidden"`
	Stable   bool           `json:"stable"`
	Network  string         `json:"network"`
	Timeout  int            `json:"timeout_ms"`
}

func (s browserStep) validate() error {
	if err := s.Target.validate(s.Ref, s.Selector, false); err != nil {
		return err
	}
	if s.Ref != "" && s.Selector != "" {
		return fmt.Errorf("不能同时使用 ref 和 selector")
	}
	if s.Op != "wait" && (s.Hidden || s.Stable || s.Network != "" || s.Timeout != 0) || s.Op != "type" && s.Clear || s.Op != "key" && s.Key != "" {
		return fmt.Errorf("步骤参数与操作不符")
	}
	switch s.Op {
	case "click", "type", "select":
		if s.Target == nil && strings.TrimSpace(s.Ref) == "" && strings.TrimSpace(s.Selector) == "" {
			return fmt.Errorf("缺少操作目标")
		}
		if (s.Op == "click") != (s.Text == nil) {
			return fmt.Errorf("type 和 select 需要 text，click 不接受 text")
		}
	case "key":
		if strings.TrimSpace(s.Key) == "" || s.Text != nil || s.Selector != "" || s.Ref != "" || s.Target != nil {
			return fmt.Errorf("key 步骤仅接受按键名称")
		}
	case "wait":
		if s.Ref != "" || s.Target != nil || s.Hidden && s.Selector == "" || s.Timeout < 0 || s.Timeout > 15000 || s.Selector == "" && !s.Stable && s.Network == "" && (s.Text == nil || *s.Text == "") {
			return fmt.Errorf("等待条件无效")
		}
	default:
		return fmt.Errorf("不支持的步骤")
	}
	return nil
}

// 先校验全部步骤，再固定标签页。已执行的操作不重放。
func (m *browserMCPServer) runBatch(ctx context.Context, raw json.RawMessage) (string, error) {
	var batch struct {
		TabID string        `json:"tab_id"`
		Steps []browserStep `json:"steps"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if !json.Valid(raw) || dec.Decode(&batch) != nil || len(batch.Steps) < 1 || len(batch.Steps) > 12 {
		return "", fmt.Errorf("批量操作需要 1 至 12 个有效步骤，请检查字段")
	}
	for i, s := range batch.Steps {
		if err := s.validate(); err != nil {
			return "", fmt.Errorf("第 %d 步参数错误，未执行：%w", i+1, err)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	start, err := m.exec.call(ctx, browserShellReq{Op: "batchStart", TabID: batch.TabID})
	if err != nil {
		return "", err
	}
	var state struct {
		TabID  string
		Cursor uint64
	}
	if json.Unmarshal(start, &state) != nil || state.TabID == "" || batch.TabID != "" && state.TabID != batch.TabID {
		return "", fmt.Errorf("无法固定批量操作标签页")
	}
	if _, busy := m.batches.LoadOrStore(state.TabID, struct{}{}); busy {
		return "", fmt.Errorf("该标签页已有批量操作正在执行")
	}
	defer m.batches.Delete(state.TabID)
	m.setOverlay(ctx, "Running steps...")
	defer m.setOverlay(ctx, "Thinking...")
	var summary []string
	since := state.Cursor
	for i, s := range batch.Steps {
		fail := func(err error) (string, error) {
			return "", fmt.Errorf("第 %d 步 %s 停止，之前 %d 步已执行，未回滚：%w", i+1, s.Op, i, err)
		}
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		req := browserShellReq{Op: s.Op, TabID: state.TabID, Target: s.Target, Ref: s.Ref, Selector: s.Selector, Clear: s.Clear, Key: s.Key}
		if s.Text != nil {
			req.Text = *s.Text
		}
		if s.Op == "wait" {
			w := browserWait{TabID: state.TabID, Selector: s.Selector, Hidden: s.Hidden, Text: req.Text, Stable: s.Stable, Network: s.Network, Timeout: s.Timeout}
			if s.Network != "" {
				w.Since = since
				w.RequireSuccess = true
			}
			result, err := m.waitConditions(ctx, w)
			if err != nil {
				return fail(err)
			}
			summary = append(summary, result)
			continue
		}
		data, err := m.exec.call(ctx, req)
		if err != nil {
			return fail(err)
		}
		var info struct {
			TabID                                    string
			Since                                    uint64
			Dispatched, Pending, FeedbackUnavailable bool
			VisibleStatus                            string
			Network, Console, Requests               []string
		}
		if json.Unmarshal(data, &info) != nil || !info.Dispatched || info.TabID != state.TabID {
			return fail(fmt.Errorf("操作回执异常，请检查当前页面"))
		}
		if len(info.Network) > 0 {
			return fail(fmt.Errorf("操作已派发，请求失败：%s", info.Network[0]))
		}
		since = info.Since
		line := s.Op
		if info.Pending {
			line += " pending"
		}
		if info.FeedbackUnavailable {
			line += " feedback unavailable"
		}
		if len(info.Requests) > 0 {
			line += " " + info.Requests[len(info.Requests)-1]
		}
		if len(info.Console) > 0 {
			line += " " + info.Console[0]
		}
		if info.VisibleStatus != "" {
			line += " " + info.VisibleStatus
		}
		summary = append(summary, activityText(line, 240))
	}
	return fmt.Sprintf("%s · %d steps\n%s", state.TabID, len(summary), strings.Join(summary, "\n")), nil
}
