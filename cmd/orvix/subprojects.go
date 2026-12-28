package main

import (
	"fmt"
	"net/http"
	"orvix/internal/mobilemodel"
	"os"
	"path/filepath"
	"strings"
)

type projectOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Only offer direct, non-hidden directories inside the already authorized root.
func (e *workspaceEngine) childProjects() []projectOption {
	var list []projectOption
	if !e.cfg.Subprojects {
		return list
	}
	entries, _ := os.ReadDir(e.project.Dir)
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || strings.HasPrefix(name, ".") || name != remoteText(name) || name != strings.TrimSpace(name) {
			continue
		}
		list = append(list, projectOption{mobilemodel.ID("project", e.project.ID, name), name})
	}
	return list
}

// Called before serving requests. Bind legacy chats once, even if more projects are added later.
func (e *workspaceEngine) initDefaultSubproject() error {
	name := e.cfg.DefaultSubproject
	if name == "" {
		return nil
	}
	id := mobilemodel.ID("project", e.project.ID, name)
	p, ok := e.subproject(id)
	if !ok || p.Name != name {
		return fmt.Errorf("默认子项目 %q 不可用，请检查一级目录和 subprojects 配置", name)
	}
	changed := false
	for _, rec := range e.store.sessions {
		if rec.ProjectID != e.project.ID || rec.ProjectDir != e.project.Dir || rec.Subproject != "" {
			continue
		}
		rec.Subproject = id
		if rec.Workspace == "" {
			rec.WorkspaceName = name
		}
		changed = true
	}
	if changed {
		if err := e.store.saveSessions(); err != nil {
			return fmt.Errorf("保存默认子项目会话失败：%w", err)
		}
	}
	e.defaultSubproject = id
	return nil
}

func (e *workspaceEngine) projectOptions() []projectOption {
	children := e.childProjects()
	if e.defaultSubproject == "" {
		return append([]projectOption{{e.project.ID, e.project.Name}}, children...)
	}
	return children
}

func (e *workspaceEngine) projectKey(r *http.Request) string {
	if !e.cfg.Subprojects {
		return ""
	}
	id := r.URL.Query().Get("project")
	if id == "" || id == e.project.ID {
		return e.defaultSubproject
	}
	return id
}

func (e *workspaceEngine) subproject(id string) (verifiedProject, bool) {
	if id == "" {
		return e.project, true
	}
	for _, p := range e.childProjects() {
		if id == p.ID {
			dir := filepath.Join(e.project.Dir, p.Name)
			sub, err := resolveProjectDir(dir, id, p.Name)
			return sub, err == nil && sub.Dir == dir && sub.verifyIntact() == nil
		}
	}
	return verifiedProject{}, false
}
