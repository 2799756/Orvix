package main

import (
	"archive/tar"
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/sys/windows"
	"orvix/internal/connect"
	"orvix/internal/tailbridge"
)

//go:embed cmd/orvix/deploy/runtime/*.service cmd/orvix/deploy/runtime/install.sh
var remoteRuntime embed.FS

type accountRequest struct {
	AutoHTTPS, STUN, Linger, AccountFull      bool
	Tailscale                                 bool
	Join                                      bool
	Action, Origin, User, Password, Name, SSH string
	Port                                      int
	Projects                                  []string
}

var sshTarget = regexp.MustCompile(`^([a-zA-Z0-9_][a-zA-Z0-9_.-]*@)?[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
var hubHostname = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]*$`)

func (q accountRequest) installArgs() ([]string, error) {
	if !sshTarget.MatchString(q.SSH) || len(q.SSH) > 255 || q.Port < 1 || q.Port > 65535 {
		return nil, errors.New("请检查 SSH 主机和端口")
	}
	if (q.AutoHTTPS || q.STUN) && (q.Join || q.Tailscale) || q.Join && q.Tailscale {
		return nil, errors.New("执行节点不能启用认证服务")
	}
	if !q.Tailscale {
		origin, err := connect.Origin(q.Origin)
		if err != nil {
			return nil, err
		}
		u, _ := url.Parse(origin)
		if q.AutoHTTPS && (u.Port() != "" || !strings.Contains(u.Hostname(), ".") || net.ParseIP(u.Hostname()) != nil) {
			return nil, errors.New("自动 HTTPS 需要独立域名，不可填写 IP 或非标准端口")
		}
		if !hubHostname.MatchString(u.Hostname()) || strings.HasSuffix(u.Host, ":") {
			return nil, errors.New("账号服务器域名无效")
		}
		if strings.TrimSpace(q.User) == "" || len(q.User) > 128 || len(q.Password) < 12 || len(q.Password) > 72 {
			return nil, errors.New("请填写账号和 12 至 72 字节的密码")
		}
	}
	return []string{"-T", "-a", "-x", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "ClearAllForwardings=yes", "-o", "ConnectTimeout=10", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=3", "-p", strconv.Itoa(q.Port), q.SSH}, nil
}

func (q accountRequest) archive(ctx context.Context, arch string, load func(context.Context) ([]byte, error)) (*bytes.Buffer, error) {
	if q.Tailscale {
		q.Origin = "https://orvix.internal"
	}
	if arch != "arm64" {
		return nil, errors.New("远程部署仅支持 Linux ARM64")
	}
	origin, err := connect.Origin(q.Origin)
	if err != nil {
		return nil, err
	}
	unit := "orvix-hub.service"
	if q.Tailscale || q.Join {
		unit = "orvix-worker.service"
	}
	files := map[string][]byte{"settings.env": []byte("ORVIX_ORIGIN=" + origin + "\nORVIX_PORT=17837\n")}
	if q.AccountFull && (q.Join || q.Tailscale) {
		files["settings.env"] = append(files["settings.env"], "ORVIX_ACCOUNT_FULL=true\nORVIX_SUBPROJECTS=true\n"...)
	}
	files["orvix.gz"], err = load(ctx)
	if err != nil {
		return nil, err
	}
	files[unit], err = remoteRuntime.ReadFile("cmd/orvix/deploy/runtime/" + unit)
	if err != nil {
		return nil, err
	}
	for _, name := range []string{"mobile.html", "mobile.js", "mobile.css", "mobile-sw.js", "manifest.webmanifest", "mobile-icon.png"} {
		data, err := workbenchFiles.ReadFile("workbench/assets/" + name)
		if err != nil {
			return nil, err
		}
		files["assets/"+name] = data
	}
	if q.Tailscale {
		files[unit] = bytes.Replace(files[unit], []byte("--linked "), []byte("--tailscale "), 1)
	} else if q.Join {
		name := q.SSH
		if _, host, ok := strings.Cut(q.SSH, "@"); ok {
			name = host
		}
		cred, err := connect.Enroll(ctx, http.DefaultClient, origin, connect.Account{User: strings.TrimSpace(q.User), Password: q.Password, Name: name})
		if err != nil {
			return nil, err
		}
		files["config/link.json"], err = json.Marshal(cred)
		if err != nil {
			return nil, err
		}

	} else {
		files["settings.env"] = append(files["settings.env"], fmt.Sprintf("ORVIX_STUN=%t\nORVIX_AUTO_HTTPS=%t\n", q.STUN, q.AutoHTTPS)...)
		hash, err := bcrypt.GenerateFromPassword([]byte(q.Password), 12)
		if err != nil {
			return nil, err
		}
		files["config/account.json"], err = json.Marshal(struct {
			User string
			Hash []byte
		}{strings.TrimSpace(q.User), hash})
		if err != nil {
			return nil, err
		}
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for name, b := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Size: int64(len(b)), Mode: 0600}); err != nil {
			return nil, err
		}
		if _, err := tw.Write(b); err != nil {
			return nil, err
		}
	}
	return &buf, tw.Close()
}

func installRemote(ctx context.Context, q accountRequest) (string, error) {
	args, err := q.installArgs()
	if err != nil {
		return "", err
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	run := func(script string, input io.Reader) (string, error) {
		cmd := exec.CommandContext(ctx, filepath.Join(system, "OpenSSH", "ssh.exe"), append(args, script)...)
		hideGit(cmd)
		cmd.Stdin = input
		out, err := cmd.Output()
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return strings.TrimSpace(string(out)), err
	}
	tailStatus := func() (string, error) {
		raw, err := run(`cat "$HOME/.local/share/orvix-hub/config/tail-status.json"`, nil)
		var st tailbridge.State
		if err != nil || len(raw) > 8192 || json.Unmarshal([]byte(raw), &st) != nil {
			return "", errors.New("无法读取私网状态，请检查 SSH 和服务器上的 Orvix 服务")
		}
		if st.Login != "" {
			if !regexp.MustCompile(`^https://login\.tailscale\.com/[A-Za-z0-9/_-]+$`).MatchString(st.Login) {
				return "", errors.New("无效的 Tailscale 登录地址")
			}
			return "请在浏览器中授权服务器加入同一 Tailscale 账号，然后刷新设备列表。", openURL(st.Login)
		}
		if st.Origin != "" {
			return "服务器已接入 Tailscale，可在「我的设备」中查看。", nil
		}
		return "服务器状态：" + st.Status + "。可再次检查连接。", nil
	}
	if q.Action == "tailCheck" {
		return tailStatus()
	}
	role := "hub"
	if q.Tailscale || q.Join {
		role = "worker"
	}
	setup := "role=" + role + "\nhttps=no\nlinger=no\n"
	if q.AutoHTTPS {
		setup += "https=yes\n"
	}
	if q.Linger {
		setup += "linger=yes\n"
	}
	platform, err := run(setup+`if test -e "$HOME/.local/share/orvix-hub" || test -e "$HOME/.config/systemd/user/orvix-hub.service" || test -e "$HOME/.config/systemd/user/orvix-worker.service"; then echo existing; elif test "$role" = worker && { test -e "$HOME/projects/orvix-workspace" || test -L "$HOME/projects/orvix-workspace"; }; then echo workspace-exists;
 elif test "${https:-no}" = yes && { ! test -x /usr/lib/systemd/systemd-socket-proxyd || ! sudo -n true || ! command -v ss >/dev/null || test -n "$(ss -H -ltn 'sport = :443')" || test -e /etc/systemd/system/orvix-https.socket || test -e /etc/systemd/system/orvix-https.service; }; then echo tls-unavailable;
 elif test "$role" = worker && ! PATH="$HOME/.local/bin:/usr/local/bin:/usr/bin:/bin" command -v codex >/dev/null; then echo no-codex;
 else uname -sm; fi`, nil)
	if err != nil {
		return "", fmt.Errorf("SSH 连接失败，请检查 OpenSSH 主机记录和密钥登录：%w", err)
	}
	workspaceExists := errors.New("目标已有 ~/projects/orvix-workspace，已停止安装以保留原目录")
	if platform == "workspace-exists" {
		return "", workspaceExists
	}
	if platform == "tls-unavailable" {
		return "", errors.New("自动 HTTPS 需要空闲的 443、systemd-socket-proxyd 和免密 sudo。可改用已有 HTTPS 代理")
	}
	if platform == "no-codex" {
		return "", errors.New("执行服务器未找到 Codex CLI，请在 ~/.local/bin 或系统路径安装并登录")
	}
	if platform == "existing" {
		return "", errors.New("目标已有 Orvix 服务，已保留原配置")
	}
	arch := map[string]string{"Linux aarch64": "arm64", "Linux arm64": "arm64"}[platform]
	archive, err := q.archive(ctx, arch, linuxRuntime)
	if err != nil {
		return "", err
	}
	script, err := remoteRuntime.ReadFile("cmd/orvix/deploy/runtime/install.sh")
	if err != nil {
		return "", err
	}
	out, err := run(setup+strings.ReplaceAll(string(script), "\r\n", "\n"), archive)
	if out == "workspace-exists" {
		return "", workspaceExists
	}
	if out == "existing" {
		return "", errors.New("目标已有 Orvix 服务，已停止安装并保留原配置")
	}
	if err != nil || !strings.Contains(out, "orvix-ready") {
		if q.Join || q.Tailscale {
			return "", errors.New("执行节点安装未完成，请检查用户服务 orvix-worker.service 和 Codex 配置")
		}
		return "", errors.New("认证服务安装未完成，请检查用户服务 orvix-hub.service 和 17837 端口")
	}
	if q.Tailscale {
		msg, err := tailStatus()
		if err != nil {
			return "已安装，请稍后检查连接以完成 Tailscale 授权。", nil
		}
		if strings.Contains(out, "Linger=no") {
			msg += " 当前用户退出后服务可能停止。"
		}
		return msg, nil
	}
	msg := "认证服务已安装。请将 HTTPS 代理转发到 127.0.0.1:17837，再部署执行服务器。"
	if q.AutoHTTPS {
		msg = "认证服务已部署，首次通过域名访问时自动申请 HTTPS 证书并续签。"
	}
	if q.Join {
		msg = "执行节点已安装。请用浏览器登录认证服务器，在“我的设备”查看连接状态。"
	}
	if strings.Contains(out, "Linger=no") {
		msg += "当前用户退出后服务可能停止。"
	}
	return msg, nil
}
