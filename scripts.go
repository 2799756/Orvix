package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
)

// 仅允许能作为 cmd 单个参数传递的脚本名，避免执行拼接的命令。
var safeScript = regexp.MustCompile(`^[\p{L}0-9_@./][\p{L}0-9_@./:+-]*$`)

// readScripts 按包管理器和脚本名生成可执行命令，文件写入中保留旧列表。
func readScripts(dir, manager string) (map[string]Task, bool) {
	b, err := os.ReadFile(filepath.Join(dir, "package.json"))
	var pkg struct {
		Scripts        map[string]string
		PackageManager string
	}
	if err != nil || json.Unmarshal(b, &pkg) != nil {
		return nil, false
	}
	pm := detectNodeManagerFromPlan(dir, manager, pkg.PackageManager, true)
	prefix := pm + " run "
	primary := ""
	for _, k := range []string{"dev", "start", "serve"} {
		if strings.TrimSpace(pkg.Scripts[k]) != "" && !webpackBuild(pkg.Scripts[k]) {
			primary = k
			break
		}
	}
	out := map[string]Task{}
	for k, v := range pkg.Scripts {
		if strings.TrimSpace(v) == "" || !safeScript.MatchString(k) {
			continue
		}
		label := k
		switch k {
		case primary:
			label = "启动前端"
		case "build":
			label = "构建前端"
		case "build:prod":
			label = "编译（生产环境）"
		case "build:stage":
			label = "编译（预发布环境）"
		}
		out[k] = Task{Name: label, Command: prefix + k, Service: k == primary}
	}
	if primary == "" && webpackBuild(pkg.Scripts["dev"]) {
		// 沿用原启动任务的编号、收藏和依赖，另保留根目录的单次编译入口。
		www := filepath.Join(dir, "www")
		var site struct {
			Scripts        map[string]string
			PackageManager string
		}
		data, err := os.ReadFile(filepath.Join(www, "package.json"))
		if err == nil && json.Unmarshal(data, &site) == nil && strings.TrimSpace(site.Scripts["serve"]) != "" && !webpackBuild(site.Scripts["serve"]) {
			out[":dev"] = out["dev"]
			pm := detectNodeManagerFromPlan(www, manager, site.PackageManager, true)
			out["dev"] = Task{Name: "启动前端", Dir: "www", Command: pm + " run serve", Service: true}
		}
	}
	return out, true
}

func webpackBuild(script string) bool {
	args := strings.Fields(script)
	if len(args) == 0 || args[0] != "webpack" || strings.ContainsAny(script, "&|;") {
		return false
	}
	for _, arg := range args[1:] {
		if arg == "serve" || arg == "watch" || arg == "--watch" || arg == "-w" || strings.HasPrefix(arg, "--watch=") {
			return false
		}
	}
	return true
}

// 旧项目仅更新未手改的 webpack 启动项，不在启动时同步其他脚本。
func (p *Project) upgradeWebpackStart() {
	old, ok := p.Scripts["dev"]
	if !ok || !old.Service || old.Dir != "" {
		return
	}
	next, ok := readScripts(p.Dir, p.Runtime.Manager)
	if !ok || next["dev"].Dir != "www" {
		return
	}
	for _, task := range p.Tasks {
		if task.ID == old.ID && reflect.DeepEqual(task, old) {
			scripts := maps.Clone(p.Scripts)
			scripts["dev"] = next["dev"]
			scripts[":dev"] = next[":dev"]
			mergeScripts(p, scripts, nil)
			return
		}
	}
}

// buildScript 区分编译命令和其他可选脚本。
func buildScript(k string) bool { return k == "build" || strings.HasPrefix(k, "build:") }

// mergeScripts 用上次识别的快照区分自动命令、手动修改和用户删除。
func mergeScripts(p *Project, next map[string]Task, runs map[string]*run) {
	byID := map[string]string{}
	for k, t := range p.Scripts {
		byID[t.ID] = k
	}
	tasks := make([]Task, 0, len(p.Tasks)+len(next))
	used := map[string]bool{}
	for _, t := range p.Tasks {
		if k, auto := byID[t.ID]; auto {
			old := p.Scripts[k]
			n, exists := next[k]
			if r := runs[t.ID]; r != nil && r.active() {
				next[k] = old
			} else if reflect.DeepEqual(t, old) {
				if !exists {
					// 已停止且未被手动保留的脚本随列表移除，释放对应日志。
					delete(runs, t.ID)
					continue
				}
				n.ID = t.ID
				t = n
			}
			if exists || next[k].ID != "" {
				n = next[k]
				n.ID = t.ID
				next[k] = n
			}
		}
		tasks = append(tasks, t)
		used[t.Command] = true
	}
	keys := make([]string, 0, len(next))
	for k, n := range next {
		if n.ID != "" {
			continue
		}
		if old, ok := p.Scripts[k]; ok {
			n.ID = old.ID
			next[k] = n
			continue
		}
		if used[n.Command] {
			for _, t := range tasks {
				if t.Command == n.Command {
					n.ID = t.ID
					break
				}
			}
			next[k] = n
			continue
		}
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if next[a].Service != next[b].Service {
			return next[a].Service
		}
		if buildScript(a) != buildScript(b) {
			return buildScript(a)
		}
		return a < b
	})
	for _, k := range keys {
		n := next[k]
		n.ID = id()
		next[k] = n
		tasks = append(tasks, n)
	}
	p.Tasks = tasks
	p.Scripts = next
}

type projectScriptChange struct {
	ProjectID   string   `json:"projectId"`
	ProjectName string   `json:"projectName"`
	Added       []string `json:"added,omitempty"`
	Updated     []string `json:"updated,omitempty"`
	Removed     []string `json:"removed,omitempty"`
}

type scriptSyncSummary struct {
	Changed  bool                  `json:"changed"`
	Added    int                   `json:"added"`
	Updated  int                   `json:"updated"`
	Removed  int                   `json:"removed"`
	Projects []projectScriptChange `json:"projects,omitempty"`
	Message  string                `json:"message"`
}

// diffProjectTasks 对比同步前后的任务变化，生成可读的增删改明细。
func diffProjectTasks(before, after []Task) (added, updated, removed []string) {
	oldByID := make(map[string]Task, len(before))
	for _, t := range before {
		oldByID[t.ID] = t
	}
	newByID := make(map[string]Task, len(after))
	for _, t := range after {
		newByID[t.ID] = t
		old, existed := oldByID[t.ID]
		if !existed {
			added = append(added, t.Name)
		} else if old.Command != t.Command || old.Name != t.Name || old.Service != t.Service || old.Dir != t.Dir {
			updated = append(updated, t.Name)
		}
	}
	for _, t := range before {
		if _, exists := newByID[t.ID]; !exists {
			removed = append(removed, t.Name)
		}
	}
	return added, updated, removed
}

// syncAndSaveScripts 锁外读取各项目，批量落盘成功后再替换任务列表和日志索引。
func (a *App) syncAndSaveScripts() (bool, error) {
	summary, err := a.syncAndSaveScriptsWithSummary()
	return summary.Changed, err
}

// syncAndSaveScriptsWithSummary 批量同步脚本并返回各项目的增删改汇总。
func (a *App) syncAndSaveScriptsWithSummary() (scriptSyncSummary, error) {
	a.mu.Lock()
	items := append([]Project(nil), a.projects...)
	a.mu.Unlock()
	updates := make([]map[string]Task, len(items))
	for i, p := range items {
		updates[i], _ = readScripts(p.Dir, p.Runtime.Manager)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	var list []Project
	var runs map[string]*run
	var summary scriptSyncSummary
	for idx, item := range items {
		next := updates[idx]
		if next == nil {
			continue
		}
		for i, p := range a.projects {
			if p.ID != item.ID || p.Dir != item.Dir || p.Runtime.Manager != item.Runtime.Manager {
				continue
			}
			if maps.EqualFunc(p.Scripts, next, func(old, fresh Task) bool { old.ID = ""; return reflect.DeepEqual(old, fresh) }) {
				break
			}
			if list == nil {
				list = append([]Project(nil), a.projects...)
				runs = maps.Clone(a.runs)
			}
			beforeTasks := append([]Task(nil), p.Tasks...)
			mergeScripts(&p, next, runs)
			list[i] = p
			added, updated, removed := diffProjectTasks(beforeTasks, p.Tasks)
			if len(added) > 0 || len(updated) > 0 || len(removed) > 0 {
				summary.Added += len(added)
				summary.Updated += len(updated)
				summary.Removed += len(removed)
				summary.Projects = append(summary.Projects, projectScriptChange{
					ProjectID:   p.ID,
					ProjectName: p.Name,
					Added:       added,
					Updated:     updated,
					Removed:     removed,
				})
			}
			break
		}
	}
	if list == nil {
		summary.Message = "项目脚本已是最新"
		return summary, nil
	}
	if err := persistProjects(a.file, list); err != nil {
		return scriptSyncSummary{}, err
	}
	for i, old := range a.projects {
		a.reconcileRestartsLocked(old, &list[i])
	}
	a.projects, a.runs = list, runs
	a.cancelPersistProjects()
	seen := map[string]bool{}
	for _, p := range list {
		for _, t := range p.Tasks {
			seen[t.ID] = true
		}
	}
	a.pruneTaskExtrasLocked(seen)
	invalidateProjectRuntimeSummaryCache()
	summary.Changed = true
	var parts []string
	if summary.Added > 0 {
		parts = append(parts, fmt.Sprintf("新增 %d", summary.Added))
	}
	if summary.Updated > 0 {
		parts = append(parts, fmt.Sprintf("更新 %d", summary.Updated))
	}
	if summary.Removed > 0 {
		parts = append(parts, fmt.Sprintf("移除 %d", summary.Removed))
	}
	if len(parts) > 0 {
		summary.Message = "已同步脚本：" + strings.Join(parts, "、")
	} else {
		summary.Message = "已同步最新项目脚本"
	}
	return summary, nil
}
