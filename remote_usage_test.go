package main

import (
	"encoding/json"
	"fmt"
	"orvix/internal/mobileusage"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRemoteUsageProjectAndGrants(t *testing.T) {
	s, e := testRemoteEndpoint(t)
	store := &chatStore{file: filepath.Join(t.TempDir(), "agent-sessions.json")}
	for _, key := range []string{"p", "foreign", ""} {
		store.recordUsage(callStat{Agent: "Codex", Model: "private", OriginProject: key, At: time.Now().UnixMilli(), Tokens: &tokenCount{Total: 20}}, nil)
	}
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	e.d.history = store.db
	e.d.latest.Limits = []allowance{{Agent: "Codex", Name: "private", WindowMins: 300, Remaining: 80}}
	invite := remoteManageTest(t, s, e, "invite", "")["invite"].(string)
	pair := remoteCallTest(e, "POST", "pair", fmt.Sprintf(`{"invite":%q}`, invite), nil, "")
	cookie := pair.Result().Cookies()[0]
	if got := remoteCallTest(e, "GET", "usage?project=foreign", "", cookie, ""); got.Code != 403 {
		t.Fatal(got.Code)
	}
	for _, execute := range []bool{false, true} {
		e.mu.Lock()
		e.grants.Execute = execute
		e.mu.Unlock()
		got := remoteCallTest(e, "GET", "usage?project=p", "", cookie, "")
		var report mobileusage.Report
		if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &report) != nil || strings.Contains(got.Body.String(), "private") || len(report.Days) != 1 || report.Days[0].Total != 20 || (len(report.Limits) == 1) != execute {
			t.Fatal(got.Code, got.Body)
		}
	}
}
