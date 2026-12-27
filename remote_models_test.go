package main

import (
	"encoding/json"
	"orvix/internal/mobilemodel"
	"strings"
	"testing"
)

func TestRemotePhoneDesktopPhone(t *testing.T) {
	store, p, c := remoteCommandFixture(t)
	p.AgyCurrent = "custom"
	p.AgyCatalog = &agyCatalog{Models: []string{"gemini-helium"}, DefaultModel: "gemini-helium", Auto: true}
	c.request.Selection = &mobilemodel.Selection{ID: mobilemodel.ID("Antigravity", "custom", "gemini-helium"), Write: true}
	c.request.AllowWrite = true
	id, err := c.execute(store, p, true)
	if err != nil {
		t.Fatal(err)
	}
	s := store.items[0]
	store.queue = nil
	s.Status, s.Thread = "已完成", "native"
	desktop := agentRequest{Project: "p", Lead: "Antigravity", agyProfile: "custom", AgyModel: "gemini-helium", Write: true, Permission: "full", Prompt: "电脑接着聊"}
	if err := store.handle(chatCommand{ID: s.ID, SendID: s.SendID + 1, Action: "send", Request: desktop}, p.State.dirs); err != nil {
		t.Fatal(err)
	}
	view := func() remoteSession {
		d := &dashboard{latest: workspacePacket{State: p.State, Chats: store.sessionSummaries(p.State.dirs, s.ID, true)}}
		return d.remoteSessionViews("p", id, remoteGrants{})[0]
	}
	if view().CanControl {
		t.Fatal("手机不能接管完全访问中的任务")
	}
	store.queue = nil
	s.Status = "已完成"
	for _, restored := range []bool{false, true} {
		if restored {
			s.fullAccess = false
		}
		v := view()
		if !v.CanControl || v.Writes || v.Selection == nil || v.Selection.Write {
			t.Fatal("电脑完成后手机无法只读续聊")
		}
		c.request = remoteCommandRequest{ID: id, Action: "send", Version: v.Version, RequestID: "follow", Text: "手机再接着聊", Selection: v.Selection, AllowWrite: true}
		c.request.Selection.Write = true
		if _, err := c.execute(store, p, true); err == nil {
			t.Fatal("手机继承了电脑写入权限")
		}
		c.request.Selection.Write = false
	}
	previous := s.SendID
	if got, err := c.execute(store, p, true); err != nil || got != id {
		t.Fatal(got, err)
	}
	if len(store.items) != 1 || len(store.queue) != 1 || s.SendID <= previous || s.Thread != "native" || store.queue[0].Write || store.queue[0].Permission != "" || !store.queue[0].remote {
		t.Fatal("未以只读方式接续原会话")
	}
}

func TestRemoteModelChoice(t *testing.T) {
	store, p, c := remoteCommandFixture(t)
	p.Configs = agentProfiles{{Name: "local-a", Home: t.TempDir(), Label: "工作"}, {Name: "local-b", Home: t.TempDir(), Label: "mail@example.org"}, {Name: "off", Disabled: true}, {Name: "claude-main", Claude: true, Home: t.TempDir(), Label: "研发"}}
	store.profiles = p.Configs
	p.Profiles = []string{"local-a", "local-b"}
	m := codexModel{Model: "model-a", SupportedReasoningEfforts: []struct{ ReasoningEffort string }{{"high"}, {"xhigh"}}}
	p.Models = []codexModel{m}
	p.Catalogs = map[string]instanceCatalog{"local-b": {Models: []codexModel{m}}}
	p.AgyCurrent = "custom"
	p.AgyCatalog = &agyCatalog{Models: []string{"gemini-4-neon"}, Efforts: map[string][]string{"gemini-4-neon": {"high", "xhigh"}}, DefaultModel: "gemini-4-neon"}
	catalog := p.remoteModels("p")
	raw, _ := json.Marshal(catalog)
	for _, secret := range []string{"local-a", "local-b", "mail@example.org", "claude-main", p.Configs[0].Home} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("目录暴露实例信息 %s", raw)
		}
	}
	pick := mobilemodel.Selection{ID: mobilemodel.ID("Codex", "local-b", "model-a"), Effort: "xhigh"}
	c.request.Selection = &pick
	for _, bad := range []mobilemodel.Selection{{ID: "invalid"}, {ID: pick.ID, Effort: "low"}, {ID: pick.ID, Write: true}} {
		c.request.Selection = &bad
		if _, err := c.execute(store, p, true); err == nil || len(store.queue) != 0 {
			t.Fatal("接受越权选择", bad)
		}
	}
	c.request.Selection = &pick
	p.Configs[1].Disabled = true
	if _, err := c.execute(store, p, true); err == nil {
		t.Fatal("接受已停用账号")
	}
	p.Configs[1].Disabled = false
	id, err := c.execute(store, p, true)
	if err != nil {
		t.Fatal(err)
	}
	req := store.queue[0]
	if req.Profile != "local-b" || req.Effort != "xhigh" || req.Model != "model-a" || req.Write || req.AllowSwitch || !req.remote {
		t.Fatalf("模型未传递 %s", req.Lead)
	}
	s := store.items[0]
	for _, next := range []struct{ lead, profile, model, effort string }{{"Claude Code", "claude-main", "sonnet", "medium"}, {"Antigravity", "custom", "gemini-4-neon", "xhigh"}, {"Codex", "local-a", "model-a", "high"}} {
		c.request = remoteCommandRequest{ID: id, Action: "stop", RequestID: "stop", Version: remoteVersion(s)}
		if _, err := c.execute(store, p, true); err != nil {
			t.Fatal(err)
		}
		choice := mobilemodel.Selection{ID: mobilemodel.ID(next.lead, next.profile, next.model), Effort: next.effort}
		c.request = remoteCommandRequest{ID: id, Action: "send", RequestID: "switch", Version: remoteVersion(s), Text: "继续", Selection: &choice}
		if _, err := c.execute(store, p, true); err != nil {
			t.Fatal(next.lead, err)
		}
		if remotePick(s) != choice || !store.queue[0].AllowSwitch || !store.queue[0].remote || !remoteSafeSession(s) || p.Selected != 88 {
			t.Fatal("切换未保留会话、权限或桌面选择", s.Lead, remotePick(s), choice)
		}
	}
}

func TestRemoteExplicitFullAccess(t *testing.T) {
	store, p, c := remoteCommandFixture(t)
	c.request.AllowWrite = true
	c.request.Selection = &mobilemodel.Selection{ID: p.remoteModels("p").Default, Write: true, Mode: "full"}
	if _, err := c.execute(store, p, true); err == nil {
		t.Fatal("仅有写入权限的设备不能请求完全访问")
	}
	c.request.AllowFull = true
	id, err := c.execute(store, p, true)
	if err != nil {
		t.Fatal(err)
	}
	s := store.items[0]
	if store.queue[0].Permission != "full" || !remoteSafeSession(s) || remotePick(s).Mode != "full" {
		t.Fatal("手机完全访问模式未生效")
	}
	store.queue = nil
	s.Status, s.Thread = "已完成", "native"
	pick := remotePick(s)
	if !remoteSafeSession(s) || pick.Mode != "full" || !pick.Write {
		t.Fatal("完成后丢失完全访问")
	}
	c.request = remoteCommandRequest{RequestID: "follow", Action: "send", ID: id, Text: "继续", Version: remoteVersion(s), AllowWrite: true, AllowFull: true, Selection: &pick}
	if _, err := c.execute(store, p, true); err != nil || store.queue[0].Permission != "full" {
		t.Fatal("续聊丢失完全访问", err)
	}
}

func TestRemotePermissionModes(t *testing.T) {
	for _, mode := range []string{"read", "review", "auto", "full", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			store, p, c := remoteCommandFixture(t)
			c.request.AllowFull, c.request.AllowWrite = true, true
			c.request.Selection = &mobilemodel.Selection{ID: p.remoteModels("p").Default, Mode: mode, Write: mode != "read"}
			_, err := c.execute(store, p, true)
			if mode == "invalid" {
				if err == nil {
					t.Fatal("接受了未知权限")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			req := store.queue[0]
			if req.Write != (mode != "read") || req.Review != (mode == "review") || (mode == "auto" || mode == "full") && req.Permission != mode || !remoteSafeSession(store.items[0]) {
				t.Fatal("执行权限与选择不一致")
			}
		})
	}
}
