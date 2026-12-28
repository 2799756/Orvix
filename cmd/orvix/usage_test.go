package main

import (
	"context"
	"encoding/json"
	"orvix/internal/mobileusage"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestMobileUsageAccess(t *testing.T) {
	env := newRemoteTestEnv(t, true, nil)
	path := "/remote/v1/usage"
	if got := env.call("GET", path, "", nil, ""); got.Code != 401 {
		t.Fatalf("anonymous: %d", got.Code)
	}
	cookie, _, _ := env.pairAndApprove(t, false)
	env.engine.limits = []mobileusage.Limit{{Agent: "Codex", Remaining: 33}}
	env.engine.quotaAt = time.Now()
	if got := env.call("GET", path+"?project=other", "", cookie, ""); got.Code != 403 {
		t.Fatalf("foreign project: %d", got.Code)
	}
	if got := env.call("GET", path, "", cookie, ""); got.Code != 200 || !strings.Contains(got.Body.String(), `"limits":[]`) || !strings.Contains(got.Body.String(), `"days":[]`) {
		t.Fatalf("read only: %d %s", got.Code, got.Body)
	}
}

func TestMobileUsageCodex(t *testing.T) {
	runner, project := newFakeCodexRunner(t, "usage")
	env := newRemoteTestEnv(t, true, nil)
	env.engine.runner = runner
	cookie, _, _ := env.pairAndApprove(t, true)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	res, err := runner.RunTurn(ctx, codexTurnRequest{Project: project, Prompt: "test", Sandbox: "read-only"})
	if err != nil || res.Tokens == nil || res.Tokens.Total != 120 || !res.Cumulative || !res.Fresh {
		t.Fatal(res, err)
	}
	rec := &sessionRecord{ID: "1", ProjectID: env.project.ID, ProjectDir: env.project.Dir, Title: "private"}
	now := time.Now()
	rec.recordUsage(now.AddDate(0, 0, -7), res)
	rec.recordUsage(now, res)
	rec.recordUsage(now, codexTurnResult{Cumulative: true, Tokens: &mobileusage.Tokens{Input: 130, Output: 25, Cached: 42, Total: 155}})
	env.store.sessions["1"] = rec
	for _, key := range []string{"other", "wrong-dir", "sub"} {
		other := *rec
		other.ID = key
		switch key {
		case "other":
			other.ProjectID = key
		case "wrong-dir":
			other.ProjectDir = key
		case "sub":
			other.Subproject = "private"
		}
		env.store.sessions[key] = &other
	}
	response := env.call("GET", "/remote/v1/usage?project="+env.project.ID, "", cookie, "")
	var got mobileusage.Report
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &got) != nil || strings.Contains(response.Body.String(), "private") || len(got.Limits) != 1 || got.Limits[0].Remaining != 86.5 || got.Limits[0].Name != "5 小时" || got.Limits[0].Reset != 1800000000000 || len(got.Days) != 1 || got.Days[0].Calls != 2 || got.Days[0].Known != 2 || got.Days[0].Total != 155 || got.Days[0].Cached != 42 {
		t.Fatal(response.Code, response.Body)
	}
}

func TestMobileUsageAgyAccounts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix fake CLI")
	}
	env := newRemoteTestEnv(t, true, nil)
	home1, home2, bin := t.TempDir(), t.TempDir(), t.TempDir()
	for _, home := range []string{home1, home2} {
		dir := filepath.Join(home, ".gemini", "antigravity-cli")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "antigravity-oauth-token"), []byte("private"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	script := `#!/bin/sh
[ "$1 $2" = "usage --json" ] && [ "$PWD" = "$HOME" ] && [ -z "$CPA_API_KEY" ] || exit 1
echo '{"Status":"SUCCESS","Command":{"Data":{"Groups":[{"Name":"private","Buckets":[{"Window":"5h","remaining_fraction":0.72},{"Window":"private","remaining_fraction":2}]}]}}}'
`
	if err := os.WriteFile(filepath.Join(bin, "agy"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("CPA_API_KEY", "private")
	e := env.engine
	e.cfg.AgyHome, e.cfg.AgySecondHome = home1, home2
	e.cfg.AgyModels, e.cfg.AgySecondModels = "pro", "pro"
	got := e.mobileLimits(t.Context())
	if len(got) != 2 || got[0].Remaining != 72 || got[0].Name == got[1].Name || strings.Contains(got[0].Name, "private") || !strings.Contains(got[1].Name, "5 小时") {
		t.Fatal(got)
	}
}

func TestMobileUsageSavedAfterTurn(t *testing.T) {
	env := newRemoteTestEnv(t, true, &stubTurnRunner{fn: func(_ context.Context, req codexTurnRequest) (codexTurnResult, error) {
		return codexTurnResult{Text: "reply", Tokens: &mobileusage.Tokens{Input: 17, Output: 1, Total: 18}}, nil
	}})
	cookie, csrf, _ := env.pairAndApprove(t, true)
	command := env.call("POST", "/remote/v1/commands", `{"action":"new","requestId":"usage1","text":"test"}`, cookie, csrf)
	if command.Code != 200 {
		t.Fatal(command.Code, command.Body)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		response := env.call("GET", "/remote/v1/usage", "", cookie, "")
		var report mobileusage.Report
		if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &report) != nil {
			t.Fatal(response.Code, response.Body)
		}
		if len(report.Days) == 1 && report.Days[0].Total == 18 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(response.Body)
		}
		time.Sleep(10 * time.Millisecond)
	}
	saved, err := newStateStore(env.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, rec := range saved.sessions {
		if len(rec.Usage) == 1 && rec.Usage[0].Total == 18 {
			return
		}
	}
	t.Fatal("usage was not saved")
}
