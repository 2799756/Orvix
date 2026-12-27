package main

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The administrator lists project units explicitly. Never enumerate other host services.
var unitName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.@-]{0,100}\.service$`)

func mobileUnits() []string {
	var units []string
	for _, name := range strings.Split(os.Getenv("ORVIX_MOBILE_SERVICES"), ",") {
		if unitName.MatchString(name) && !slices.Contains(units, name) && len(units) < 16 {
			units = append(units, name)
		}
	}
	return units
}
func (e *workspaceEngine) controlService(d authenticatedDevice, r commandRequest) (string, int, string) {
	if !e.full(d) || !slices.Contains(mobileUnits(), r.ID) || !e.auth.AllowCommand(d.ID) {
		return "", 403, "服务未授权"
	}
	action := r.Action
	if action == "stopService" {
		action = "stop"
	}
	ctx, cancel := context.WithTimeout(d.Ctx, 8*time.Second)
	defer cancel()
	err := exec.CommandContext(ctx, "systemctl", "--user", "--no-ask-password", action, r.ID).Run()
	if err != nil {
		return "", 409, "服务操作未完成，请刷新查看状态"
	}
	e.audit.Log(d.ID, e.project.Name, r.Action, r.ID, "ok", r.RequestID)
	return r.ID, 200, ""
}
func mobileServices(w http.ResponseWriter, r *http.Request, d authenticatedDevice) {
	ctx, cancel := context.WithTimeout(d.Ctx, 6*time.Second)
	defer cancel()
	units := mobileUnits()
	if r.URL.Path == "/remote/v1/service-log" {
		id := r.URL.Query().Get("id")
		if !slices.Contains(units, id) {
			w.WriteHeader(403)
			return
		}
		b, err := exec.CommandContext(ctx, "journalctl", "--user", "--unit="+id, "--no-pager", "-n", "100", "--truncate-newline").Output()
		if err != nil {
			w.WriteHeader(409)
			return
		}
		writeJSON(w, 200, truncateRunes(redactExcerpt(string(b)), 32768))
		return
	}
	list := []rpcObject{}
	for _, id := range units {
		b, _ := exec.CommandContext(ctx, "systemctl", "--user", "is-active", id).Output()
		state := strings.TrimSpace(string(b))
		list = append(list, rpcObject{"id": id, "name": strings.TrimSuffix(id, ".service"), "running": state == "active", "status": state})
	}
	writeJSON(w, 200, list)
}
