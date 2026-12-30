package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type relayProject struct {
	q         agentRequest
	dir       string
	emit      func(agentEvent)
	decisions <-chan string
	mask      *secretMask
}

func relayProjectTool() mcpToolDef {
	return mcpToolDef{Name: "project", Description: "操作本地项目，每次只调用一次。list 列目录，read 读取 UTF-8 文本，write 写入完整 text（覆盖时 old 必须与当前文件完全一致），command 运行 PowerShell 命令。路径用项目相对路径和 /。禁止读取或输出凭据。", InputSchema: map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"action"},
		"properties": rpcFields{"action": rpcFields{"type": "string", "enum": []string{"list", "read", "write", "command"}}, "path": rpcFields{"type": "string"}, "text": rpcFields{"type": "string"}, "old": rpcFields{"type": "string"}, "command": rpcFields{"type": "string"}},
	}}
}

type projectOperation struct {
	Action, Path, Command string
	Text, Old             *string
}

// 脱敏器会规整换行和首尾空白，未命中敏感内容时保留原文供覆盖校验。
func relayRedacted(text string) bool {
	normalized := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	return redactExcerpt(text) != strings.TrimSpace(normalized)
}

func (p *relayProject) run(ctx context.Context, raw json.RawMessage) (string, error) {
	q := p.q
	if q.Lead != "API" || !q.Write || q.side || q.remote || q.Plan || q.Project == standaloneChat || (!q.Review && q.Permission != "full" && q.Permission != "auto") {
		return "", errors.New("未授权 API 项目工具")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var op projectOperation
	if json.Unmarshal(raw, &op) != nil {
		return "", errors.New("项目操作格式错误")
	}
	kind, title := "read", op.Action+" "+op.Path
	switch op.Action {
	case "list":
		if op.Path == "" {
			op.Path = "."
		}
	case "read":
	case "write":
		if op.Text == nil || len(*op.Text) > maxReviewFile || strings.ContainsRune(*op.Text, 0) {
			return "缺少文本或超出可编辑范围", nil
		}
		kind = "edit"
	case "command":
		if strings.TrimSpace(op.Command) == "" || len(op.Command) > 12000 || strings.ContainsRune(op.Command, 0) {
			return "命令无效或过长", nil
		}
		kind, title = "command", op.Command
	default:
		return "项目操作无效", nil
	}
	if kind != "command" && !(op.Action == "list" && op.Path == ".") && !reviewable(op.Path) {
		return "路径不在项目工具允许范围内", nil
	}
	if q.Review || kind == "command" && q.Permission != "full" {
		detail := "API 请求本机操作，结果会发送给当前 API 服务。\n" + title
		if kind == "edit" {
			detail += "\n拟写入内容：\n" + *op.Text
		}
		if len(detail) > 16000 || relayRedacted(detail) {
			return "操作过长或含敏感信息，无法完整审核，已拒绝", nil
		}
		a := beginActivity(id(), "approval", "API 操作审批")
		p.emit(agentEvent{ID: q.ID, Agent: q.Lead, Approval: detail, ActivityItem: &a})
		var err error
		select {
		case <-ctx.Done():
			err = ctx.Err()
		case choice := <-p.decisions:
			if choice != "accept" {
				err = errors.New("用户拒绝了本次 API 操作")
			}
		}
		p.emit(agentEvent{ID: q.ID, Agent: q.Lead, ActivityItem: a.finish(err)})
		if err != nil {
			return "", err
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	item := beginActivity(id(), kind, title)
	p.emit(agentEvent{ID: q.ID, Agent: q.Lead, ActivityItem: &item})
	var result string
	var err error
	e := agentEvent{ID: q.ID, Agent: q.Lead}
	if kind == "command" {
		result, err = relayCommand(ctx, p.dir, op.Command)
		code, status := 0, "completed"
		var exit *agentExitError
		if errors.As(err, &exit) {
			code, status = int(exit.code), "failed"
		}
		if (err == nil || exit != nil) && q.roundTests != nil {
			q.roundTests.verify(&e, p.dir, p.dir, op.Command, status, result, &code)
		}
	} else {
		result, err = p.file(op)
	}
	if err != nil {
		result = "操作失败：" + err.Error() + "\n" + result
	}
	if op.Action == "read" && err == nil {
		if len(result) > 64000 || relayRedacted(result) {
			result = "文件过长或含敏感信息，无法完整返回"
		}
	} else {
		result = activityText(result, 64000)
	}
	if p.mask != nil {
		result = p.mask.clean(result)
	}
	e.ActivityItem = item.finish(err)
	p.emit(e)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return result, nil
}

func (p *relayProject) file(op projectOperation) (string, error) {
	root, err := os.OpenRoot(p.dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if op.Action == "list" {
		f, err := root.Open(filepath.FromSlash(op.Path))
		if err != nil {
			return "", err
		}
		defer f.Close()
		entries, err := f.ReadDir(1000)
		if err != nil && err != io.EOF {
			return "", err
		}
		var names []string
		for _, entry := range entries {
			name := entry.Name()
			if !reviewable(name) || entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			if entry.IsDir() {
				name += "/"
			}
			names = append(names, name)
		}
		return strings.Join(names, "\n"), nil
	}
	img, err := readImage(root, op.Path)
	if err != nil {
		return "", err
	}
	old := string(img.data)
	if op.Action == "read" {
		if !img.present {
			return "文件不存在", nil
		}
		return old, nil
	}
	if img.present && (op.Old == nil || *op.Old != old) || !img.present && op.Old != nil {
		return "", errors.New("文件内容不匹配，请重新读取")
	}
	mode := img.mode
	var prior *string
	if img.present {
		prior = &old
	} else {
		mode = 0644
	}
	after := fileImage{data: []byte(*op.Text), mode: mode, present: true}
	err = replaceCheckedImage(root, op.Path, img, after, func() {
		if p.q.report != nil {
			p.q.report([]reportedChange{acpChange(op.Path, prior, op.Text)})
		}
	})
	if err != nil {
		return "", err
	}
	return "写入成功", nil
}

// 使用固定的系统 PowerShell，通过标准输入传递脚本。进程树沿用 Orvix 的 Job 和取消机制。
func relayCommand(ctx context.Context, dir, command string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	script := "$ErrorActionPreference='Stop'; [Console]::InputEncoding=[Console]::OutputEncoding=[Text.UTF8Encoding]::new($false); $code=[Console]::In.ReadToEnd(); try { & ([ScriptBlock]::Create($code)) 2>&1; if ($null -ne $LASTEXITCODE) {exit $LASTEXITCODE} } catch { Write-Output $_.Exception.Message; exit 1 }"
	return agentTransport(ctx, []string{shell, "-NoProfile", "-NonInteractive", "-Command", script}, dir, false, func(r, w *os.File) (string, error) {
		if _, err := io.WriteString(w, command); err != nil {
			return "", err
		}
		w.Close()
		data, err := io.ReadAll(io.LimitReader(r, 64001))
		if err != nil {
			return "", err
		}
		if _, err = io.Copy(io.Discard, r); err != nil {
			return "", err
		}
		if len(data) > 64000 {
			return fmt.Sprintf("%s\n[输出截断]", activityText(string(data), 63000)), nil
		}
		return string(data), nil
	})
}
