package main

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
)

// 固定脚本随程序发布，只通过标准输入传递已打开的附件。
//go:embed attachment_ocr.ps1
var pdfReader string

func extractPDF(ctx context.Context, file *os.File) ([]byte, error) {
	text, err := extractResource(ctx, file, "pdftotext", "-enc", "UTF-8", "-", "-")
	if err == nil && !pdfNeedsOCR(text) {
		return text, nil
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", pdfReader)
	cmd.Dir = system
	hideGit(cmd)
	var out boundedMedia
	cmd.Stdin = file
	cmd.Stdout = struct{ io.Writer }{&out}
	cmd.WaitDelay = 2 * time.Second
	if err = cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("PDF 文字识别未完成：%w", ctx.Err())
		}
		if cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 11 {
			return nil, errors.New("Windows 未安装中文或英文 OCR，请安装对应语言的光学字符识别组件")
		}
		return nil, fmt.Errorf("Windows 无法读取 PDF，请检查文件是否损坏或加密：%w", err)
	}
	if len(bytes.TrimSpace(out.Bytes())) == 0 {
		return nil, errors.New("PDF 文字层和 OCR 均未识别到文字，请提供更清晰的页面")
	}
	return out.Bytes(), nil
}

func pdfNeedsOCR(data []byte) bool {
	for page := range bytes.SplitSeq(bytes.TrimSuffix(data, []byte("\f")), []byte("\f")) {
		if len(bytes.TrimSpace(page)) == 0 || bytes.Contains(page, []byte("�")) || bytes.IndexByte(page, 0) >= 0 {
			return true
		}
	}
	return false
}
