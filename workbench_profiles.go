package main

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"
)

func (packet *workspacePacket) syncProfiles(profiles agentProfiles, health map[string]profileStatus) map[string]cliDefault {
	packet.Configs = profiles
	packet.Profiles = nil
	nextDefaults := make(map[string]cliDefault, len(profiles))
	for _, p := range profiles {
		if !p.Claude && !p.Disabled {
			packet.Profiles = append(packet.Profiles, p.Name)
		}
		if p.Disabled {
			continue
		}
		var def cliDefault
		if p.Claude {
			def.Model, def.Effort = readClaudeConfigDefaults(p.Home)
		} else {
			pub := readCodexConfigPublic(p.Home)
			def.Model, def.Effort, def.Fast = pub.DefaultModel, pub.DefaultEffort, pub.DefaultFast
		}
		if def.Model == "" {
			def.Model = health[p.Name].DefaultModel
		}
		if def.Effort == "" {
			def.Effort = health[p.Name].DefaultEffort
		}
		if !def.Fast {
			def.Fast = health[p.Name].DefaultFast
		}
		if def.Model != "" || def.Effort != "" || def.Fast {
			nextDefaults[p.Name] = def
		}
	}
	return nextDefaults
}

func (profiles agentProfiles) homes() instanceHomes {
	var homes instanceHomes
	for _, p := range profiles {
		if !p.Disabled {
			if p.Claude && homes.claude == "" {
				homes.claude = p.Home
			}
			if !p.Claude && homes.codex == "" {
				homes.codex = p.Home
				homes.config = p.ConfigHome
			}
		}
	}
	return homes
}

// 每个窗口独立维护请求时间。回调在工作台事件循环内检查账号切换和失效请求。
type agyModelLoader struct {
	last              time.Time
	packet            *workspacePacket
	cache             *modelCache
	dir               string
	ctx               context.Context
	dispatch          func(func())
	updateQuotaStatus func(string, func(*quotaProviderStatus))
}

func (loader *agyModelLoader) query(force bool) {
	packet, cache, dir := loader.packet, loader.cache, loader.dir
	freshSince := loader.last
	if entry := cache.Entries[packet.AgyCurrent]; entry.Google != nil {
		freshSince = entry.Saved
	}
	if !force && packet.AgyCurrent != "" && packet.AgyCatalog != nil && packet.AgyError == "" && time.Since(freshSince) < modelFreshness {
		return
	}
	if packet.AgyChecking || isAgyAccountAction(packet.CLIBusy) || !force && time.Since(loader.last) < 15*time.Second || slices.Contains(packet.MissingCLI, "Antigravity") {
		return
	}
	loader.last = time.Now()
	packet.AgyChecking = true
	current := loader.last
	identity := packet.AgyCurrent
	entries := maps.Clone(cache.Entries)
	if packet.AgyCurrent != "" && packet.AgyCatalog == nil {
		packet.AgyCatalog = entries[packet.AgyCurrent].Google
	}
	dispatch := func(apply func()) {
		loader.dispatch(func() {
			if current == loader.last {
				apply()
			}
		})
	}
	updateQuotaStatus := loader.updateQuotaStatus
	go func() {
		ctx, cancel := context.WithTimeout(loader.ctx, 30*time.Second)
		defer cancel()
		ctx = withAgyHome(ctx, agyProfileHome(dir, identity))
		account, verified := verifiedAgyAccount(agyContextHome(ctx))
		var e error
		if force || !verified {
			account, e = checkAgyLogin(ctx, dir)
		}
		if e == nil && isAgyGoogleID(identity) && account != identity {
			e = errAgyLogin
		}
		loginErr := e
		var catalog *agyCatalog
		if e == nil {
			// 身份确认后先发布缓存，实时查询仍在后台继续。
			entry := entries[account]
			cached := entry.Google
			dispatch(func() {
				if packet.AgyCurrent != account {
					packet.AgyCatalog = nil
				}
				if packet.AgyCurrent != "" && packet.AgyCurrent != account || account == "gemini" || account == "custom" {
					packet.Limits = replaceAgentLimits(packet.Limits, "Antigravity", nil)
					updateQuotaStatus("Antigravity", func(s *quotaProviderStatus) { s.UpdatedAt, s.Error = 0, "" })
				}
				packet.AgyCurrent, packet.AgyNeedsLogin = account, false
				if cache.LastGoogle != account && (cache.LastGoogle != "" || cached != nil) {
					cache.LastGoogle = account
					cache.save()
				}
				if packet.AgyCatalog == nil && cached != nil {
					packet.AgyCatalog = cached
					packet.Stars = cached.favorites(packet.Stars)
					packet.AgyError = ""
				}
			})
			if force || cached == nil || time.Since(entry.Saved) >= modelFreshness {
				catalog, e = agyModels(ctx)
			}
		}
		dispatch(func() {
			packet.AgyChecking = false
			if errors.Is(e, errAgyLogin) {
				packet.AgyNeedsLogin = true
				packet.markAgySignedOut(identity)
				cache.LastGoogle = ""
				cache.save()
				packet.AgyCurrent = ""
				packet.AgyCatalog = nil
				packet.Limits = replaceAgentLimits(packet.Limits, "Antigravity", nil)
				updateQuotaStatus("Antigravity", func(s *quotaProviderStatus) { s.UpdatedAt, s.Error = 0, "" })
				packet.AgyError = e.Error()
				return
			}
			packet.AgyNeedsLogin = false
			if isAgyGoogleID(identity) {
				packet.finishAgyCheck(identity, account, loginErr)
			}
			if catalog != nil {
				packet.AgyCatalog = catalog
				packet.Stars = catalog.favorites(packet.Stars)
				if isAgyGoogleID(account) && e == nil {
					cache.LastGoogle = account
					cache.Entries[account] = modelSnapshot{Saved: time.Now(), Google: catalog}
					cache.save()
				}
			}
			packet.AgyError = ""
			if e != nil {
				packet.AgyError = "暂时无法获取 Antigravity 模型，请重试"
				if identity != "" && loginErr != nil {
					packet.AgyError = "暂时无法确认登录状态，请检查网络后刷新"
				} else if packet.AgyCurrent == "" {
					packet.AgyError = e.Error()
				}
			}
		})
	}()
}

// 账号探测优先于慢查询，临时故障仍保留实时额度，认证失败清除旧值。
func (packet *workspacePacket) finishCodexQuota(status *quotaProviderStatus, limits, pending []allowance, probed bool, err error) {
	status.Checking = false
	switch {
	case probed:
	case err != nil:
		status.Error = err.Error()
		if quotaAuthHint(status.Error) {
			packet.Limits = replaceAgentLimits(packet.Limits, "Codex", nil)
			status.UpdatedAt = 0
			return
		}
	default:
		packet.Limits = replaceAgentLimits(packet.Limits, "Codex", limits)
		status.UpdatedAt = time.Now().UnixMilli()
		status.Error = ""
	}
	if len(pending) > 0 {
		packet.Limits = mergeCodexLimits(packet.Limits, pending)
	}
}
