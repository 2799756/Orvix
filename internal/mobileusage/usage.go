// Package mobileusage only exposes numerical usage and generic provider labels.
package mobileusage

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Limit struct {
	Agent     string  `json:"agent"`
	Name      string  `json:"name"`
	Remaining float64 `json:"remaining"`
	Reset     int64   `json:"reset"`
}

type Tokens struct {
	Input  int64 `json:"input"`
	Output int64 `json:"output"`
	Cached int64 `json:"cached"`
	Total  int64 `json:"total"`
}

type Day struct {
	Date  string `json:"date"`
	Calls int    `json:"calls"`
	Known int    `json:"known"`
	Tokens
}

type Report struct {
	Today  string `json:"today"`
	first  string
	Limits []Limit `json:"limits"`
	Days   []Day   `json:"days"`
}

func New(now time.Time) Report {
	return Report{Today: now.Format(time.DateOnly), first: now.AddDate(0, 0, -6).Format(time.DateOnly), Limits: []Limit{}, Days: []Day{}}
}

func (report *Report) Add(day Day) {
	if day.Date < report.first || day.Date > report.Today {
		return
	}
	i, ok := slices.BinarySearchFunc(report.Days, day.Date, func(d Day, key string) int { return strings.Compare(d.Date, key) })
	if !ok {
		report.Days = slices.Insert(report.Days, i, day)
		return
	}
	d := &report.Days[i]
	d.Calls += day.Calls
	d.Known += day.Known
	d.Total += day.Total
	d.Input += day.Input
	d.Output += day.Output
	d.Cached += day.Cached
}

// Use window length instead of provider-supplied text which may include account information.
func WindowName(mins int64, fallback string) string {
	switch {
	case mins <= 0:
		return fallback
	case mins == 10080:
		return "每周"
	case mins%1440 == 0:
		return fmt.Sprintf("%d 天", mins/1440)
	case mins%60 == 0:
		return fmt.Sprintf("%d 小时", mins/60)
	default:
		return fmt.Sprintf("%d 分钟", mins)
	}
}

var quotaWindowUnitRe = regexp.MustCompile(`(?i)(\d+)\s*(weeks?|wks?|w|days?|d|hours?|hrs?|h|mins?|minutes?|m|周|天|小时|分钟)(?:[^a-z]|$)`)

// WindowMinutes 从窗口标签提取周期时长（分钟），无法识别时返回 0。
func WindowMinutes(label string) int64 {
	s := strings.ToLower(strings.TrimSpace(label))
	if s == "" {
		return 0
	}
	if strings.Contains(s, "weekly") || strings.Contains(s, "每周") {
		return 10080
	}
	if strings.Contains(s, "daily") || strings.Contains(s, "每日") {
		return 1440
	}
	if strings.Contains(s, "hourly") || strings.Contains(s, "每小时") {
		return 60
	}
	sub := quotaWindowUnitRe.FindStringSubmatch(s)
	if len(sub) < 3 {
		return 0
	}
	n, err := strconv.ParseInt(sub[1], 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	switch sub[2] {
	case "w", "wk", "wks", "week", "weeks", "周":
		return n * 10080
	case "d", "day", "days", "天":
		return n * 1440
	case "h", "hr", "hrs", "hour", "hours", "小时":
		return n * 60
	case "m", "min", "mins", "minute", "minutes", "分钟":
		return n
	}
	return 0
}
