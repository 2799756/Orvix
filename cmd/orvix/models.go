package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"orvix/internal/mobilemodel"
)

type cachedModel struct {
	Slug       string `json:"slug"`
	Visibility string `json:"visibility"`
	Default    string `json:"default_reasoning_level"`
	Levels     []struct {
		Effort string `json:"effort"`
	} `json:"supported_reasoning_levels"`
}

// 不启动模型进程。缺失或格式不兼容时仍可使用 CLI 默认模型。
func cachedCodexModels(project string) []cachedModel {
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		home = filepath.Join(user, ".codex")
	}
	file, err := filepath.EvalSymlinks(filepath.Join(home, "models_cache.json"))
	if err != nil || !filepath.IsAbs(file) || isWithinDir(file, project) {
		return nil
	}
	info, err := os.Stat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 8<<20 {
		return nil
	}
	f, err := os.Open(file)
	if err != nil {
		return nil
	}
	defer f.Close()
	var cache struct {
		Models []cachedModel `json:"models"`
	}
	if json.NewDecoder(io.LimitReader(f, 8<<20)).Decode(&cache) != nil {
		return nil
	}
	return cache.Models
}

// 显式配置优先于本机缓存。未指定时保留 CLI 默认入口，避免改变旧会话行为。
func (c serverConfig) modelCatalog() mobilemodel.Catalog {
	var catalog mobilemodel.Catalog
	names := []string{c.CodexModel}
	if c.CodexModel == "" && c.CodexModels != "" {
		names = strings.Split(c.CodexModels, ",")
	}
	seen := map[string]bool{}
	for _, value := range names {
		value = strings.TrimSpace(value)
		if seen[value] || value == "" && c.CodexModels != "" {
			continue
		}
		seen[value] = true
		name := value
		if name == "" {
			name = "主机默认"
		}
		levels := []string{"low", "medium", "high", "xhigh"}
		if c.CodexEffort != "" {
			levels = []string{c.CodexEffort}
		}
		m := mobilemodel.Model{ID: mobilemodel.ID("Codex", "", value), Agent: "Codex", Name: name, Value: value, Efforts: levels, Default: c.CodexEffort}
		catalog.Models = append(catalog.Models, m)
		if catalog.Default == "" {
			catalog.Default = m.ID
		}
	}
	for _, v := range c.cachedModels {
		if v.Visibility != "list" || seen[v.Slug] || v.Slug == "" || validateModelName(v.Slug) != nil || remoteText(v.Slug) != v.Slug {
			continue
		}
		seen[v.Slug] = true
		m := mobilemodel.Model{ID: mobilemodel.ID("Codex", "", v.Slug), Agent: "Codex", Value: v.Slug, Name: v.Slug, Efforts: []string{}}
		for _, level := range v.Levels {
			if level.Effort != "" && validateEffort(level.Effort) == nil {
				m.Efforts = append(m.Efforts, level.Effort)
			}
		}
		if slices.Contains(m.Efforts, v.Default) {
			m.Default = v.Default
		}
		if c.CodexEffort != "" {
			if !slices.Contains(m.Efforts, c.CodexEffort) {
				continue
			}
			m.Default = c.CodexEffort
			m.Efforts = []string{m.Default}
		}
		catalog.Models = append(catalog.Models, m)
	}
	for _, a := range c.agyAccounts() {
		for _, value := range strings.Split(a.models, ",") {
			if value == "" {
				continue
			}
			catalog.Models = append(catalog.Models, mobilemodel.Model{ID: mobilemodel.ID("Antigravity", a.id, value), Agent: "Antigravity", Profile: a.home, Account: a.label, Name: value, Value: value, Efforts: []string{"low", "medium", "high", "xhigh"}, Default: "high"})
		}
	}
	for i := range catalog.Models {
		m := &catalog.Models[i]
		m.Modes = []string{"read", "review", "auto", "full"}
		if m.Agent == "Antigravity" {
			m.Modes = []string{"read", "review", "accept-edits", "full"}
		}
	}
	if c.ClaudeModels != "" {
		for _, name := range strings.Split(c.ClaudeModels, ",") {
			name = strings.TrimSpace(name)
			if name == "" || strings.HasPrefix(name, "-") || validateModelName(name) != nil || seen["claude:"+name] {
				continue
			}
			seen["claude:"+name] = true
			catalog.Models = append(catalog.Models, mobilemodel.Model{ID: mobilemodel.ID("Claude Code", "", name), Agent: "Claude Code", Name: name, Value: name, Efforts: []string{}, Modes: []string{"read", "full"}, ReadOnly: true})
		}
	}
	return catalog
}
func (c serverConfig) defaultSelection() mobilemodel.Selection {
	return mobilemodel.Selection{ID: c.modelCatalog().Default, Effort: c.CodexEffort, Write: c.CodexSandbox == "workspace-write"}
}
func (c serverConfig) modelFor(s mobilemodel.Selection) (string, error) {
	m, ok := c.modelCatalog().Resolve(s)
	if !ok || m.Agent == "Codex" && c.CodexEffort != "" && s.Effort != c.CodexEffort {
		return "", errors.New("模型或强度已不可用，请刷新后重新选择")
	}
	if s.Write && c.CodexSandbox != "workspace-write" {
		return "", errors.New("主机未授权写入")
	}
	return m.Value, nil
}

type agyAccount struct{ id, label, home, models string }

// 主账号保留旧选项编号，第二个账号即使选同名模型也使用独立会话。
func (c serverConfig) agyAccounts() [2]agyAccount {
	a := [2]agyAccount{{"", c.AgyLabel, c.AgyHome, c.AgyModels}, {"second", c.AgySecondLabel, c.AgySecondHome, c.AgySecondModels}}
	if c.AgySecondModels != "" {
		if a[0].label == "" {
			a[0].label = "账号 1"
		}
		if a[1].label == "" {
			a[1].label = "账号 2"
		}
	}
	return a
}

func (c serverConfig) validateAgyAccounts(project string) error {
	accounts := c.agyAccounts()
	if c.AgySecondModels != "" && (accounts[0].label == accounts[1].label || c.AgyModels != "" && (isWithinDir(c.AgyHome, c.AgySecondHome) || isWithinDir(c.AgySecondHome, c.AgyHome))) {
		return errors.New("AGY 账号必须使用不同的名称与独立目录")
	}
	for _, a := range accounts {
		if a.models == "" {
			continue
		}
		if !filepath.IsAbs(a.home) || isWithinDir(a.home, project) || len(a.models) > 8192 || len(a.label) > 96 || strings.ContainsAny(a.label, "/\\@\r\n") {
			return errors.New("AGY 账号名称、目录或模型列表无效")
		}
		seen := map[string]bool{}
		for _, name := range strings.Split(a.models, ",") {
			if name == "" || validateModelName(name) != nil || seen[name] {
				return errors.New("AGY 模型列表无效")
			}
			seen[name] = true
		}
	}
	return nil
}

// 切换账号时仅携带对话上下文，禁止跨账号复用原生线程编号。
func (c serverConfig) sameRunner(prev *mobilemodel.Selection, next mobilemodel.Selection) bool {
	cat := c.modelCatalog()
	old := mobilemodel.Model{Agent: "Codex"}
	if prev != nil {
		old, _ = cat.Resolve(*prev)
	}
	m, ok := cat.Resolve(next)
	return ok && (prev == nil || prev.Mode == next.Mode && prev.Write == next.Write) && old.Agent == m.Agent && old.Profile == m.Profile
}
