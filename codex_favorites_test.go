package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCodexFavoriteProfiles(t *testing.T) {
	p := workspacePacket{Configs: agentProfiles{{Name: "one"}, {Name: "four"}}, Profiles: []string{"one", "four"}, Stars: []string{"Codex|shared", "Claude Code|opus"}}
	if !p.scopeCodexStars() || p.scopeCodexStars() {
		t.Fatal("migration")
	}
	file := filepath.Join(t.TempDir(), "stars.json")
	q := agentRequest{Lead: "Codex", Profile: "four", Model: "shared"}
	if err := p.toggleFavorite(file, q); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(file)
	var saved []string
	if err != nil || json.Unmarshal(raw, &saved) != nil || !slices.Equal(saved, []string{"Codex@one|shared", "Claude Code|opus", "Codex@four|shared"}) {
		t.Fatal("reload", saved, err)
	}
	if p.toggleFavorite(filepath.Join(file, "bad"), q) == nil || !slices.Equal(saved, p.Stars) {
		t.Fatal("failed write changed stars")
	}
	if err := p.toggleFavorite(file, q); err != nil || !slices.Equal(p.Stars, saved[:2]) {
		t.Fatal("unstar", err)
	}
	q.Profile = "missing"
	if p.toggleFavorite(file, q) == nil {
		t.Fatal("unknown profile")
	}
}
