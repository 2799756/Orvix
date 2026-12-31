package mobileusage

import (
	"testing"
	"time"
)

func TestUsageWeek(t *testing.T) {
	now := time.Date(2026, 1, 2, 0, 0, 0, 0, time.FixedZone("local", 8*3600))
	r := New(now)
	for _, days := range []int{0, -7, -6, 1, 0} {
		r.Add(Day{Date: now.AddDate(0, 0, days).Format(time.DateOnly), Calls: 1, Known: 1, Tokens: Tokens{Input: 12, Output: 3, Cached: 10, Total: 15}})
	}
	if r.Today != "2026-01-02" || len(r.Days) != 2 || r.Days[0].Date != "2025-12-27" || r.Days[1].Calls != 2 || r.Days[1].Total != 30 || r.Days[1].Cached != 20 {
		t.Fatal(r)
	}
}

func TestWindowUnitBoundary(t *testing.T) {
	for _, label := range []string{"1 month", "100 ms", "2 models"} {
		if got := WindowMinutes(label); got != 0 {
			t.Errorf("%s: %d", label, got)
		}
	}
}

func TestUsageWindowLabels(t *testing.T) {
	for window, want := range map[string]string{"5h": "5 小时", "daily": "1 天", "weekly": "每周", "secret@example.com": "额度", "30 分钟": "30 分钟"} {
		if got := WindowName(WindowMinutes(window), "额度"); got != want {
			t.Errorf("%q: %q", window, got)
		}
	}
}
