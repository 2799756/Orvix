package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"unsafe"

	"github.com/pelletier/go-toml/v2"
	"golang.org/x/sys/windows"
)

const computerUseGuidance = "优先用专用接口或命令行完成后台操作。需要真实桌面交互、验证原生弹窗或操作指定外部窗口时用 Computer Use（cua_repl），先定位目标窗口，避免干扰用户。用户拒绝授权后停止该操作。"

// 官方 cua-repl 启动器带有通用 JS 执行能力，仅在本机完全访问主会话加载。
func (q agentRequest) allowComputerUse() bool {
	return q.Lead == "Codex" && q.Write && q.Permission == "full" && !q.Review && !q.remote &&
		!q.Plan && !q.Compact && !q.side && !q.simplePing && q.Helper == "" && filepath.IsAbs(q.codex.Home)
}

func (q *agentRequest) withComputerUse(args []string) []string {
	q.computerUse = false
	if q.allowComputerUse() && computerUseAllowedByConfig(q.codex) {
		if cua := computerUseArgs(os.Getenv("LOCALAPPDATA")); len(cua) > 0 {
			q.computerUse = true
			return append(args, cua...)
		}
	}
	return args
}

const computerUseWorker = "--orvix-computer-use"

// 仅桌面组件连接工作台所在桌面。Codex、命令行及其他 MCP 留在原有的隔离桌面。
func workbenchDesktop() string {
	h, _, _ := user32.NewProc("GetThreadDesktop").Call(uintptr(windows.GetCurrentThreadId()))
	var buf [256]uint16
	var size uint32
	const uoiName = 2
	if ok, _, _ := user32.NewProc("GetUserObjectInformationW").Call(h, uoiName, uintptr(unsafe.Pointer(&buf[0])), unsafe.Sizeof(buf), uintptr(unsafe.Pointer(&size))); ok == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:])
}

// MCP 通过标准管道启动子进程，在初始化工作台之前分流。只接受固定的官方程序和入口。
func init() {
	if len(os.Args) < 2 || os.Args[1] != computerUseWorker {
		return
	}
	if len(os.Args) != 3 || !runComputerUseWorker(os.Args[2]) {
		os.Exit(1)
	}
	os.Exit(0)
}

func runComputerUseWorker(desktop string) bool {
	if desktop == "" || strings.ContainsAny(desktop, `\/`) {
		return false
	}
	for _, stream := range []*os.File{os.Stdin, os.Stdout} {
		if kind, err := windows.GetFileType(windows.Handle(stream.Fd())); err != nil || kind != windows.FILE_TYPE_PIPE {
			return false
		}
	}
	local, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return false
	}
	bin, err := os.Getwd()
	if err != nil || !strings.EqualFold(bin, computerUseBin(local)) {
		return false
	}
	node := filepath.Join(bin, "node.exe")
	cmd := windows.ComposeCommandLine([]string{node, filepath.Join(bin, "node_modules/@oai/cua-repl/bin/cua-repl.mjs")})
	job, pi, err := launchManaged(node, cmd, bin, u(desktop), os.Environ(), os.Stdin, os.Stdout, os.Stderr)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(job)
	defer windows.CloseHandle(pi.Process)
	_, err = windows.WaitForSingleObject(pi.Process, windows.INFINITE)
	var code uint32
	return err == nil && windows.GetExitCodeProcess(pi.Process, &code) == nil && code == 0
}

// 尊重实例已有的 MCP 和显式禁用设置，不读取或拷贝其他账号的插件环境。
func computerUseAllowedByConfig(p agentProfile) bool {
	home, err := codexSharedHome(p.Home)
	if err != nil {
		return false
	}
	if p.ConfigHome != "" {
		// 双目录模式优先保留账号已有的本地配置，托管登录使用选中的共享资源。
		home = p.Home
		if _, err := os.Stat(filepath.Join(home, "config.toml")); os.IsNotExist(err) {
			home = p.ConfigHome
		}
	}
	file, err := os.Open(filepath.Join(home, "config.toml"))
	if os.IsNotExist(err) {
		return true
	}
	if err != nil {
		return false
	}
	defer file.Close()
	var cfg struct {
		Features struct {
			ComputerUse *bool `toml:"computer_use"`
		} `toml:"features"`
		Plugins map[string]struct {
			Enabled *bool `toml:"enabled"`
		} `toml:"plugins"`
		Servers map[string]any `toml:"mcp_servers"`
	}
	if toml.NewDecoder(file).Decode(&cfg) != nil {
		return false
	}
	_, configured := cfg.Servers["cua_repl"]
	plugin := cfg.Plugins["unified-computer-use@openai-bundled"].Enabled
	return !configured && (plugin == nil || *plugin) && (cfg.Features.ComputerUse == nil || *cfg.Features.ComputerUse)
}

// 每次从同一个版本目录选齐组件。桌面端升级后旧插件缓存中的绝对路径可能已失效。
func computerUseBin(local string) string {
	if !filepath.IsAbs(local) {
		return ""
	}
	root := filepath.Join(local, "OpenAI", "Codex", "runtimes", "cua_node")
	entries, _ := os.ReadDir(root)
	required := []string{
		"node.exe", "node_repl.exe",
		"node_modules/@oai/cua-repl/bin/cua-repl.mjs",
		"node_modules/@oai/cua/package.json",
		"node_modules/@oai/sky/bin/windows/codex-computer-use.exe",
	}
	var bin string
	var latest int64
	for _, entry := range entries {
		if !entry.IsDir() || len(entry.Name()) != 16 || strings.Trim(entry.Name(), "0123456789abcdef") != "" {
			continue
		}
		dir := filepath.Join(root, entry.Name(), "bin")
		info, err := entry.Info()
		if err != nil || info.ModTime().UnixNano() <= latest {
			continue
		}
		files, err := os.OpenRoot(dir)
		if err != nil {
			continue
		}
		incomplete := slices.ContainsFunc(required, func(name string) bool {
			f, err := files.Stat(filepath.FromSlash(name))
			return err != nil || !f.Mode().IsRegular() || f.Size() == 0
		})
		files.Close()
		if incomplete {
			continue
		}
		bin, latest = dir, info.ModTime().UnixNano()
	}
	return bin
}

func computerUseArgs(local string) []string {
	bin := computerUseBin(local)
	exe, err := os.Executable()
	desktop := workbenchDesktop()
	if bin == "" || err != nil || desktop == "" {
		return nil
	}
	node := tomlString(filepath.Join(bin, "node.exe"))
	modules := tomlString(filepath.Join(bin, "node_modules"))
	// JS 与宿主完全访问权限一致，具体应用仍由官方组件逐次请求用户授权。
	return []string{"-c", "mcp_servers.cua_repl={command=" + tomlString(exe) + ",cwd=" + tomlString(bin) +
		",args=[" + tomlString(computerUseWorker) + "," + tomlString(desktop) +
		"],env={CUA_REPL_NODE_REPL_PATH=" + tomlString(filepath.Join(bin, "node_repl.exe")) +
		",NODE_REPL_NODE_PATH=" + node + ",NODE_REPL_NODE_MODULE_DIRS=" + modules + ",NODE_REPL_TRUSTED_CODE_PATHS=" + modules +
		`,CUA_REPL_ENABLED_SURFACES="computer"},enabled_tools=["js","js_reset","turn_ended"],omit_tools_from=["code_mode","deferred"],startup_timeout_sec=10,tools={js={approval_mode="approve",output_token_limit=25000}}}`}
}

func (c *codexRPC) computerUseReady() bool {
	var r struct {
		Data []struct {
			Name  string
			Tools map[string]json.RawMessage
		}
	}
	if c.request(8, "mcpServerStatus/list", rpcFields{"serverName": "cua_repl"}, &r) != nil {
		return false
	}
	for _, s := range r.Data {
		if s.Name == "cua_repl" && strings.HasPrefix(string(s.Tools["js"]), "{") {
			return true
		}
	}
	return false
}

func computerUsePolicy() map[string]map[string]bool {
	return map[string]map[string]bool{"granular": {"mcp_elicitations": true, "rules": false, "sandbox_approval": false, "request_permissions": false, "skill_approval": false}}
}

func matchesCodexApproval(raw json.RawMessage, want any) bool {
	if len(raw) == 0 {
		_, ok := want.(string)
		return ok
	}
	if expected, ok := want.(string); ok {
		var actual string
		return json.Unmarshal(raw, &actual) == nil && actual == expected
	}
	var actual map[string]map[string]bool
	return json.Unmarshal(raw, &actual) == nil && reflect.DeepEqual(actual, want)
}

// 只处理官方应用的一次性确认，不接收自由表单、永久授权或外部跳转。
func computerUseConsent(raw json.RawMessage) (string, rpcFields, bool) {
	var p struct {
		Mode, ServerName, Message string
		RequestedSchema           struct {
			Type       string
			Required   []string
			Properties map[string]struct {
				Type  string
				Const *string
				Enum  []string
				OneOf []struct{ Const string }
			}
		}
	}
	if len(raw) > 65536 || json.Unmarshal(raw, &p) != nil || p.ServerName != "cua_repl" || p.Mode != "form" || strings.TrimSpace(p.Message) == "" ||
		len(p.Message) > 2048 || p.RequestedSchema.Type != "object" {
		return "", nil, false
	}
	content := rpcFields{}
	for key, field := range p.RequestedSchema.Properties {
		if key != "approval" || field.Type != "string" {
			return "", nil, false
		}
		// 各项约束必须同时成立，不能将互相矛盾的选项合并为可授权列表。
		if field.Enum == nil && field.OneOf == nil ||
			field.Const != nil && *field.Const != "once" ||
			field.Enum != nil && !slices.Contains(field.Enum, "once") {
			return "", nil, false
		}
		if field.OneOf != nil {
			matches := 0
			for _, option := range field.OneOf {
				if option.Const == "once" {
					matches++
				}
			}
			if matches != 1 {
				return "", nil, false
			}
		}
		content[key] = "once"
	}
	for _, key := range p.RequestedSchema.Required {
		if content[key] == nil {
			return "", nil, false
		}
	}
	return p.Message, content, true
}
