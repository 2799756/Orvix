package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// AGY uses its own file-backed login. Never pass Codex or CPA credentials to it.
type agyRunner struct{ home, bin string }

func (a agyRunner) RunTurn(ctx context.Context, req codexTurnRequest) (codexTurnResult, error) {
	var zero codexTurnResult
	bin, err := a.binary(req.Project)
	if err != nil {
		return zero, err
	}
	root := filepath.Join(a.home, ".gemini")
	base := filepath.Join(root, "antigravity-cli")
	tmp, err := os.MkdirTemp(base, "orvix-")
	if err != nil {
		return zero, errors.New("创建 AGY 权限目录失败")
	}
	defer os.RemoveAll(tmp)
	deny := []string{"command(*)", "unsandboxed(*)", "mcp(*)", "read_url(*)", "execute_url(*)"}
	mode := "default"
	if req.Sandbox == "workspace-write" {
		mode = "accept-edits"
	} else {
		deny = append(deny, "write_file(*)")
	}
	permission := "request-review"
	ask := []string{}
	if req.Mode == "review" || req.Mode == "accept-edits" {
		ask = deny
		deny = []string{}
	}
	if req.Mode == "review" {
		ask = append(ask, "write_file(*)")
		mode = "default"
	}
	if req.Mode == "full" && req.Sandbox == "workspace-write" {
		deny = []string{}
		mode = "default"
		permission = "always-proceed"
	}
	policy, _ := json.Marshal(rpcObject{"toolPermission": permission, "allowNonWorkspaceAccess": permission == "always-proceed", "permissions": rpcObject{"deny": deny, "ask": ask}})
	if err = os.WriteFile(filepath.Join(tmp, "settings.json"), policy, 0600); err != nil {
		return zero, errors.New("写入 AGY 权限失败")
	}
	cmd := exec.Command(bin, "acp", "--stdio", "--gemini-dir", root, "--cli_dir_name", filepath.Base(tmp))
	cmd.Dir = req.Project.Dir
	cmd.Env = a.env()
	configureChildProcess(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return zero, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return zero, err
	}
	if err = cmd.Start(); err != nil {
		return zero, errors.New("启动 Antigravity CLI 失败")
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { terminateProcessGroup(cmd, done, time.Second) })
	defer func() {
		in.Close()
		timer := time.AfterFunc(2*time.Second, func() { terminateProcessGroup(cmd, done, time.Second) })
		cmd.Wait()
		close(done)
		timer.Stop()
		stop()
	}()
	result, err := agySession(newCodexConn(out, in), req, mode)
	if ctx.Err() != nil {
		return zero, ctx.Err()
	}
	return result, err
}

type agySessionInfo struct {
	SessionID     string
	ConfigOptions []struct {
		ID           string
		CurrentValue string
	}
}

func (s agySessionInfo) current(key string) string {
	for _, o := range s.ConfigOptions {
		if o.ID == key {
			return o.CurrentValue
		}
	}
	return ""
}

func agySession(c *codexConn, req codexTurnRequest, mode string) (codexTurnResult, error) {
	var zero codexTurnResult
	var s agySessionInfo
	var text strings.Builder
	var betweenMessages bool
	var usage tokenUsage
	id := 0
	call := func(method string, params rpcObject, dest any) error {
		id++
		if err := c.write(rpcObject{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
			return err
		}
		for {
			f, err := c.read()
			if err != nil {
				return errors.New("AGY 连接已断开，请检查 CLI 和 Google 登录状态")
			}
			if f.Method != "" {
				if len(f.ID) > 0 {
					reply := rpcObject{"jsonrpc": "2.0", "id": f.ID}
					if f.Method == "session/request_permission" {
						reply["result"] = rpcObject{"outcome": req.agyApproval(f, s.SessionID)}
					} else {
						reply["error"] = rpcObject{"code": -32601, "message": "Unsupported request"}
					}
					if err := c.write(reply); err != nil {
						return err
					}
				} else if method == "session/prompt" && f.Method == "session/update" {
					var u struct {
						SessionID string
						Update    struct {
							Meta struct {
								Antigravity struct{ TurnUsage tokenUsage }
							} `json:"_meta"`
							SessionUpdate             string
							ToolCallID, Title, Status string
							Content                   struct{ Type, Text string }
						}
					}
					if json.Unmarshal(f.Params, &u) != nil || u.SessionID != s.SessionID {
						continue
					}
					if meter := u.Update.Meta.Antigravity.TurnUsage; meter.TotalTokens > 0 {
						usage = meter
					}
					if u.Update.SessionUpdate == "tool_call" && text.Len() > 0 {
						betweenMessages = true
					}
					if req.Step != nil && u.Update.ToolCallID != "" && (u.Update.SessionUpdate == "tool_call" || u.Update.SessionUpdate == "tool_call_update") {
						status := map[string]string{"completed": "done", "failed": "failed"}[u.Update.Status]
						if status == "" {
							status = "running"
						}
						req.Step(u.Update.ToolCallID, u.Update.Title, status)
					}
					if u.Update.SessionUpdate == "agent_message_chunk" && u.Update.Content.Type == "text" {
						if betweenMessages && u.Update.Content.Text != "" {
							text.WriteString("\n\n")
							betweenMessages = false
						}
						if text.Len()+len(u.Update.Content.Text) > 4<<20 {
							return errors.New("AGY 输出过长")
						}
						text.WriteString(u.Update.Content.Text)
						if req.OnDelta != nil {
							req.OnDelta(text.String())
						}
					}
				}
				continue
			}
			if string(f.ID) != fmt.Sprint(id) {
				continue
			}
			if f.Error != nil {
				return fmt.Errorf("AGY %s 失败，请检查登录、额度和模型配置", method)
			}
			if dest == nil {
				return nil
			}
			return json.Unmarshal(f.Result, dest)
		}
	}
	if err := call("initialize", rpcObject{"protocolVersion": 1, "clientCapabilities": rpcObject{}}, nil); err != nil {
		return zero, err
	}
	params := rpcObject{"cwd": req.Project.Dir, "mcpServers": []any{}}
	method := "session/new"
	if req.Thread != "" {
		method = "session/resume"
		params["sessionId"] = req.Thread
	}
	if err := call(method, params, &s); err != nil {
		return zero, err
	}
	if s.SessionID == "" {
		s.SessionID = req.Thread
	}
	if !validRequestID(s.SessionID) || req.Thread != "" && s.SessionID != req.Thread {
		return zero, errors.New("AGY 会话编号无效")
	}
	for _, opt := range [][2]string{{"model", req.Model}, {"thought_level", req.Effort}, {"mode", mode}} {
		key, value := opt[0], opt[1]
		if value == "" || s.current(key) == value {
			continue
		}
		var next agySessionInfo
		if err := call("session/set_config_option", rpcObject{"sessionId": s.SessionID, "configId": key, "value": value}, &next); err != nil {
			return zero, err
		}
		if next.current(key) != value {
			return zero, errors.New("AGY 未采用所选模型或权限")
		}
		s.ConfigOptions = next.ConfigOptions
	}
	if req.OnThread != nil {
		req.OnThread(s.SessionID)
	}
	var result struct {
		StopReason string
		Usage      tokenUsage
	}
	var prompt []rpcObject
	if req.Prompt != "" {
		prompt = []rpcObject{{"type": "text", "text": req.Prompt}}
	}
	for _, u := range req.Images {
		h, data, _ := strings.Cut(u, ",")
		prompt = append(prompt, rpcObject{"type": "image", "data": data, "mimeType": strings.TrimSuffix(strings.TrimPrefix(h, "data:"), ";base64")})
	}
	if err := call("session/prompt", rpcObject{"sessionId": s.SessionID, "prompt": prompt}, &result); err != nil {
		return zero, err
	}
	if result.StopReason != "end_turn" || strings.TrimSpace(text.String()) == "" {
		return zero, errors.New("AGY 未返回完整回答")
	}
	if result.Usage.TotalTokens > 0 {
		usage = result.Usage
	}
	return codexTurnResult{Tokens: usage.counts(), Text: text.String(), ThreadID: s.SessionID, Model: req.Model}, nil
}

func (a agyRunner) binary(project verifiedProject) (string, error) {
	if err := project.verifyIntact(); err != nil {
		return "", err
	}
	if !filepath.IsAbs(a.home) || isWithinDir(a.home, project.Dir) {
		return "", errors.New("AGY 账号目录无效")
	}
	bin, err := resolveCodexBinary(a.bin, project.Dir)
	if err != nil {
		return "", errors.New("找不到独立安装的 Antigravity CLI")
	}
	root := filepath.Join(a.home, ".gemini")
	base := filepath.Join(root, "antigravity-cli")
	if err := checkPrivateFilePermissions(filepath.Join(base, "antigravity-oauth-token")); err != nil {
		return "", errors.New("请检查 AGY 登录文件和权限")
	}

	return bin, nil
}

func (a agyRunner) env() []string {
	root := filepath.Join(a.home, ".gemini")
	return []string{"HOME=" + a.home, "GEMINI_HOME=" + root, "PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8", "AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1", "AGY_ACP_FORCE_FILE_STORAGE=1", "AGY_CLI_DISABLE_AUTO_UPDATE=true", "AGY_UNIFIED_LOGIN=false"}
}
