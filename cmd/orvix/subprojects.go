package main

import (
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
func (e *workspaceEngine) projectOptions() []projectOption {
	list := []projectOption{{e.project.ID, e.project.Name}}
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

func (e *workspaceEngine) projectKey(r *http.Request) string {
	if !e.cfg.Subprojects {
		return ""
	}
	id := r.URL.Query().Get("project")
	if id == e.project.ID {
		return ""
	}
	return id
}

func (e *workspaceEngine) subproject(id string) (verifiedProject, bool) {
	if id == "" {
		return e.project, true
	}
	for _, p := range e.projectOptions()[1:] {
		if id == p.ID {
			dir := filepath.Join(e.project.Dir, p.Name)
			sub, err := resolveProjectDir(dir, id, p.Name)
			return sub, err == nil && sub.Dir == dir && sub.verifyIntact() == nil
		}
	}
	return verifiedProject{}, false
}
