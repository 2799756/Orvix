package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

// 仅通过标准输入传递已授权的文件。禁止外部 URL、任意输出路径及调用者提供的命令行。
type boundedMedia struct{ bytes.Buffer }

func (b *boundedMedia) Write(p []byte) (int, error) {
	if b.Len()+len(p) > 16<<20 {
		return 0, errors.New("媒体提取结果过大")
	}
	return b.Buffer.Write(p)
}
func extractResource(ctx context.Context, src io.Reader, tool string, args ...string) ([]byte, error) {
	path := lookupProgram(tool)
	// 部分 Windows 安装只有 imageio-ffmpeg 自带的二进制，不启动 Python 或加载项目模块。
	if path == "" && tool == "ffmpeg" {
		if python := lookupProgram("python.exe"); python != "" {
			dir := filepath.Join(filepath.Dir(python), "Lib", "site-packages", "imageio_ffmpeg", "binaries")
			files, _ := filepath.Glob(filepath.Join(dir, "ffmpeg-win-*-v*.exe"))
			path = firstProgram(files...)
		}
	}
	if path == "" {
		return nil, fmt.Errorf("未安装 %s，无法提取内容，原文件仍可用", tool)
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	hideGit(cmd)
	var out boundedMedia
	cmd.Stdin = src
	cmd.Stdout = struct{ io.Writer }{&out}
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s 提取失败：%w", tool, err)
	}
	return extractedContent(tool, out.Bytes())
}

func extractedContent(tool string, out []byte) ([]byte, error) {
	if tool == "pdftotext" && len(bytes.TrimSpace(out)) == 0 {
		return nil, errors.New("PDF 未提取到文字，可能是扫描件或缺少字体映射，请先 OCR 或发送页面图片")
	}
	if len(out) == 0 {
		return nil, errors.New("未提取到内容")
	}
	return out, nil
}
func frameTool() mcpToolDef {
	return mcpToolDef{Name: "attachment_frame", Description: "从已授权的视频按指定秒数提取一帧静态图片。", InputSchema: map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"item", "seconds"}, "properties": map[string]any{
			"item": rpcFields{"type": "integer", "minimum": 1}, "seconds": rpcFields{"type": "number", "minimum": 0, "maximum": 86400},
		}}}
}
func (s *attachmentSet) frame(ctx context.Context, raw json.RawMessage) (map[string]any, error) {
	var q struct {
		Item    int
		Seconds float64
	}
	if json.Unmarshal(raw, &q) != nil || q.Item < 1 || q.Seconds < 0 || q.Seconds > 86400 {
		return nil, errors.New("视频参数无效")
	}
	s.mu.RLock()
	if q.Item > len(s.files) {
		s.mu.RUnlock()
		return nil, errors.New("附件编号无效")
	}
	key := s.files[q.Item-1].ID
	s.mu.RUnlock()
	switch filepath.Ext(key) {
	case ".mp4", ".mov", ".webm", ".m4v", ".avi", ".mkv", ".gif":
	default:
		return nil, errors.New("附件不是支持的视频类型")
	}
	f, e := openResource(s.root, key)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	img, e := extractResource(ctx, f, "ffmpeg", "-nostdin", "-v", "error", "-protocol_whitelist", "pipe", "-format_whitelist", "mov,matroska,webm,avi,gif", "-i", "pipe:0", "-ss", strconv.FormatFloat(q.Seconds, 'f', 3, 64), "-frames:v", "1", "-vf", "scale=w='min(1600,iw)':h='min(1600,ih)':force_original_aspect_ratio=decrease", "-f", "image2pipe", "-vcodec", "png", "pipe:1")
	if e != nil {
		return nil, e
	}
	return map[string]any{"content": []map[string]any{{"type": "image", "mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(img)}}}, nil
}

// 仅对模型目录声明支持的输入启用。超限或不匹配时仍有原文件引用。
func (q agentRequest) audioInput() []rpcFields {
	if q.resources == nil || !q.nativeAudio {
		return nil
	}
	var out []rpcFields
	var total int64
	for _, f := range q.UploadedFiles {
		ext := filepath.Ext(f.ID)
		if ext != ".wav" && ext != ".mp3" {
			continue
		}
		total += f.Size
		if total > 32<<20 {
			return nil
		}
		file, err := openResource(q.resources.root, f.ID)
		if err != nil {
			return nil
		}
		var header [12]byte
		_, e := io.ReadFull(file, header[:])
		file.Close()
		if e != nil {
			return nil
		}
		if ext == ".wav" && (string(header[:4]) != "RIFF" || string(header[8:]) != "WAVE") {
			return nil
		}
		if ext == ".mp3" && string(header[:3]) != "ID3" && !(header[0] == 0xff && header[1]&0xe0 == 0xe0) {
			return nil
		}
		out = append(out, rpcFields{"type": "localAudio", "path": filepath.Join(q.resources.root, f.ID)})
	}
	return out
}
