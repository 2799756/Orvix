package main

import (
	"orvix/internal/claudeinput"

	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Claude uses its own login. Do not pass CPA or Gemini credentials to this process.
type claudeRunner struct{ bin string }

func (c claudeRunner) RunTurn(ctx context.Context, r codexTurnRequest) (codexTurnResult, error) {
	var zero codexTurnResult
	if err := r.Project.verifyIntact(); err != nil {
		return zero, err
	}
	bin, err := resolveCodexBinary(c.bin, r.Project.Dir)
	if err != nil {
		return zero, errors.New("Claude Code 不可用")
	}
	args := []string{"-p", "--model", r.Model, "--setting-sources", "user", "--strict-mcp-config"}
	switch {
	case r.Mode == "full" && r.Sandbox == "workspace-write":
		args = append(args, "--dangerously-skip-permissions")
	case r.Sandbox == "read-only":
		args = append(args, "--permission-mode", "dontAsk", "--tools", "Read,Grep,Glob")
	default:
		return zero, errors.New("请为 Claude Code 选择只读或完全访问")
	}
	if r.Thread != "" {
		if !validRequestID(r.Thread) {
			return zero, errors.New("无效的 Claude 会话")
		}
		args = append(args, "--resume", r.Thread)
	}
	var stdin io.Reader = strings.NewReader(r.Prompt)
	if len(r.Images) > 0 {
		var msg bytes.Buffer
		if err := claudeinput.Write(&msg, r.Thread, r.Prompt, r.Images); err != nil {
			return zero, err
		}
		stdin = &msg
		args = append(args, "--input-format", "stream-json", "--output-format", "stream-json", "--verbose")
	} else {
		args = append(args, "--output-format", "json")
	}
	cmd := exec.Command(bin, args...)
	cmd.Dir = r.Project.Dir
	for _, k := range []string{"HOME", "PATH", "USER", "LANG", "TMPDIR", "CLAUDE_CONFIG_DIR", "ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL", "ANTHROPIC_AUTH_TOKEN"} {
		if v, ok := os.LookupEnv(k); ok {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	cmd.Stdin = stdin
	configureChildProcess(cmd)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return zero, err
	}
	if err = cmd.Start(); err != nil {
		return zero, errors.New("启动 Claude Code 失败")
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { terminateProcessGroup(cmd, done, time.Second) })
	b, readErr := io.ReadAll(io.LimitReader(out, maxCodexOutputBytes+1))
	out.Close()
	err = cmd.Wait()
	close(done)
	stop()
	if ctx.Err() != nil {
		return zero, ctx.Err()
	}
	if readErr != nil || len(b) > maxCodexOutputBytes {
		return zero, errors.New("Claude Code 输出异常")
	}
	if len(r.Images) > 0 {
		// stream-json 最后一行是最终结果，之前的进度事件不写入回复。
		b = bytes.TrimSpace(b)
		b = b[bytes.LastIndexByte(b, '\n')+1:]
	}
	var reply struct {
		Usage struct {
			Input  int64 `json:"input_tokens"`
			Output int64 `json:"output_tokens"`
			Read   int64 `json:"cache_read_input_tokens"`
			Create int64 `json:"cache_creation_input_tokens"`
		}
		Result string
		ID     string `json:"session_id"`
		Failed bool   `json:"is_error"`
	}
	if err != nil || json.Unmarshal(b, &reply) != nil || reply.Failed || !validRequestID(reply.ID) || r.Thread != "" && reply.ID != r.Thread {
		return zero, errors.New("Claude Code 执行失败，请检查登录与模型配置")
	}
	u := reply.Usage
	if min(u.Input, u.Read, u.Create) < 0 || max(u.Input, u.Read, u.Create) > 1<<53 {
		return codexTurnResult{ThreadID: reply.ID, Text: reply.Result, Model: r.Model}, nil
	}
	input := u.Input + u.Read + u.Create
	counts := tokenUsage{InputTokens: input, OutputTokens: u.Output, CachedReadTokens: u.Read, TotalTokens: input + u.Output}
	return codexTurnResult{Tokens: counts.counts(), ThreadID: reply.ID, Text: reply.Result, Model: r.Model}, nil
}
