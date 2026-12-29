package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestCodexSharedLoginHome 验证默认账号直连、新账号独立认证和原生会话，共用配置、插件与技能。
func TestCodexSharedLoginHome(t *testing.T) {
	base := t.TempDir()
	t.Setenv("APPDATA", base)
	t.Setenv("USERPROFILE", base)
	shared, dir := filepath.Join(base, ".codex"), filepath.Join(base, "Orvix")
	write := func(home, name, body string) {
		t.Helper()
		path := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := atomicWrite(path, []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	check := func(home, name, body string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(home, name))
		if err != nil || string(data) != body {
			t.Fatalf("%s 不符：%v", name, err)
		}
	}
	cfg := "[features]\nprefer_mxc = true\n[mcp_servers.demo]\ncommand = 'demo'\n"
	write(shared, "config.toml", cfg)
	write(shared, "AGENTS.md", "guide")
	write(shared, "auth.json", "main")
	store := chatStore{file: filepath.Join(dir, "history.json")}
	if err := store.loadInstances(); err != nil {
		t.Fatal(err)
	}
	if len(store.profiles) != 1 || store.profiles[0].Home != shared {
		t.Fatal("未直接使用默认账号")
	}
	for _, name := range []string{"A", "B"} {
		if err := store.addLoginProfile(agentProfile{Name: name}); err != nil {
			t.Fatal(err)
		}
		p, err := store.profiles.resolve(name)
		if err != nil {
			t.Fatal(err)
		}
		if codexResourceHome(p.Home) != shared || isManagedCodexHome(dir, p.Home) {
			t.Fatal("资源路径或账号类型错误")
		}
		if err := prepareCodexLoginHome(p.Home, shared); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(p.Home, "auth.json")); !os.IsNotExist(err) {
			t.Fatal("不应继承主账号登录")
		}
		for _, file := range []string{"auth.json", "auth.lock", "sessions/test", "state_5.sqlite", "models_cache.json"} {
			write(p.Home, file, name)
		}
		check(p.Home, "AGENTS.md", "guide")
		check(p.Home, "config.toml", cfg)
	}
	a, b := store.profiles[1].Home, store.profiles[2].Home
	for _, file := range []string{"plugins/demo", "skills/demo"} {
		write(a, file, "plugin")
		check(b, file, "plugin")
		check(shared, file, "plugin")
	}
	key := codexCacheKey(a)
	write(shared, "config.toml", "model = 'gpt-5'\n")
	if key == codexCacheKey(a) || readCodexConfigPublic(a).DefaultModel != "gpt-5" {
		t.Fatal("公共配置变更后仍使用旧配置")
	}
	if err := os.Remove(filepath.Join(shared, "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	for _, p := range store.profiles[1:] {
		if err := prepareCodexLoginHome(p.Home, shared); err != nil {
			t.Fatal(err)
		}
		check(p.Home, "config.toml", "model = 'gpt-5'\n")
		if _, err := os.Stat(filepath.Join(p.Home, "AGENTS.md")); !os.IsNotExist(err) {
			t.Fatal("已删除的公共指令仍存在")
		}
		for _, file := range []string{"auth.json", "auth.lock", "sessions/test", "state_5.sqlite", "models_cache.json"} {
			check(p.Home, file, p.Name)
		}
	}
	check(shared, "auth.json", "main")
	relay := "model_provider='cpa'\nmodel='gpt-5'\n[model_providers.cpa]\nenv_key='CPA_API_KEY'\n[profiles.demo]\nmodel_provider='cpa'\n[mcp_servers.demo]\ncommand='demo'\n"
	write(shared, "config.toml", relay)
	if err := prepareCodexLoginHome(a, shared); err != nil {
		t.Fatal(err)
	}
	check(shared, "config.toml", relay)
	raw, err := os.ReadFile(filepath.Join(a, "config.toml"))
	if err != nil || strings.Contains(string(raw), "cpa") || !strings.Contains(string(raw), "mcp_servers") || readCodexConfigPublic(a).Provider != "openai" || readCodexEnvTarget(a).issue(nil) != "" {
		t.Fatal("登录账号错误继承了中转站配置", err)
	}

}

// TestCodexShareBoundaries 验证外部目录和 API 账号不被接管，冲突目录不被覆盖。
func TestCodexShareBoundaries(t *testing.T) {
	base := t.TempDir()
	t.Setenv("APPDATA", base)
	t.Setenv("USERPROFILE", base)
	for _, home := range []string{filepath.Join(base, "login-codex-external"), filepath.Join(base, "Orvix", "agent-homes", "codex-api")} {
		if codexResourceHome(home) != home {
			t.Fatal("不应共享", home)
		}
	}
	dst := filepath.Join(base, "local", "plugins")
	if err := os.MkdirAll(dst, 0700); err != nil {
		t.Fatal(err)
	}
	if err := prepareCodexLoginHome(filepath.Dir(dst), filepath.Join(base, ".codex")); err == nil {
		t.Fatal("接管了冲突目录")
	}
	if fi, err := os.Lstat(dst); err != nil || !fi.IsDir() {
		t.Fatal("原目录未保留")
	}
}

func TestCodexSharedAPIHome(t *testing.T) {
	base := t.TempDir()
	t.Setenv("APPDATA", base)
	t.Setenv("USERPROFILE", base)
	shared := filepath.Join(base, ".codex")
	home := filepath.Join(base, "Orvix", "agent-homes", "codex-123")
	write := func(dir, name, data string) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) string {
		b, e := os.ReadFile(filepath.Join(home, name))
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	cfg := "model='own'\n[model_providers.custom]\nbase_url='local'\n"
	write(home, "config.toml", cfg)
	write(home, "auth.json", "private")
	write(home, "skills/old", "old")
	write(shared, "auth.json", "main")
	write(shared, "config.toml", "model='main'\n[model_providers.main]\nbase_url='main'\n[mcp_servers.demo]\ncommand='demo'\n[plugins.'test@local']\nenabled=true\n")
	write(shared, "AGENTS.md", "guide")
	write(shared, "skills/example", "skill")
	write(shared, "plugins/example", "plugin")
	if got, e := codexSharedHome(home); e != nil || got != shared || codexResourceHome(home) != home {
		t.Fatal("wrong home")
	}
	for range 2 {
		if err := prepareCodexLoginHome(home, shared); err != nil {
			t.Fatal(err)
		}
		got := read("config.toml")
		if !strings.HasPrefix(got, cfg) || strings.Contains(got, "main") || !strings.Contains(got, "demo") || !strings.Contains(got, "test@local") || read("auth.json") != "private" || read("AGENTS.md") != "guide" || read("skills/example") != "skill" || read("plugins/example") != "plugin" || read("skills.orvix-backup/old") != "old" {
			t.Fatal("resource isolation failed")
		}
	}
	write(shared, "config.toml", "")
	if err := prepareCodexLoginHome(home, shared); err != nil || read("config.toml") != cfg {
		t.Fatal("stale shared config", err)
	}
}

func TestCodexAPIResourceChoice(t *testing.T) {
	base := t.TempDir()
	t.Setenv("APPDATA", base)
	dir := filepath.Join(base, "Orvix")
	s := chatStore{file: filepath.Join(dir, "history.json"), jobs: agentSessions{}}
	custom := t.TempDir()
	for _, independent := range []bool{false, true} {
		p, err := s.addCodexProvider(codexProviderInput{Key: "sk-test", Independent: independent, ResourceHome: custom})
		if err != nil {
			t.Fatal(err)
		}
		got, err := codexSharedHome(p.Home)
		if err != nil || p.Home == custom || independent && got != p.Home || !independent && got != custom {
			t.Fatal(got, err)
		}
		if !independent {
			if err := os.Remove(custom); err != nil {
				t.Fatal(err)
			}
			if _, err := codexSharedHome(p.Home); err == nil {
				t.Fatal("missing resource directory accepted")
			}
		}
	}
	if _, err := s.addCodexProvider(codexProviderInput{Key: "sk-test", ResourceHome: "relative"}); err == nil {
		t.Fatal("relative path accepted")
	}
}

func TestCodexOverlay(t *testing.T) {
	dir, home, shared := t.TempDir(), t.TempDir(), t.TempDir()
	for _, item := range []struct{ dir, name, data string }{{home, "auth.json", "private"}, {shared, "auth.json", "default"}, {home, "config.toml", "private config"}, {shared, "config.toml", "shared config"}, {shared, "AGENTS.md", "instructions"}} {
		if err := os.WriteFile(filepath.Join(item.dir, item.name), []byte(item.data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s := chatStore{file: filepath.Join(dir, "history.json"), jobs: agentSessions{}}
	p := agentProfile{Name: "Codex4", Home: home, ConfigHome: shared}
	if err := s.profileChange("addProfile", p); err != nil {
		t.Fatal(err)
	}
	profiles, err := loadProfiles(filepath.Join(dir, "codex-profiles.json"))
	if err != nil || len(profiles) != 1 || profiles[0].Home != home || profiles[0].ConfigHome != shared {
		t.Fatalf("双目录未保存 %v %v", profiles, err)
	}
	pair := withInstances(t.Context(), home, "", shared).Value(instanceContext{}).(instanceHomes)
	if env := pair.codexEnv([]string{"CODEX_SQLITE_HOME=old", "CODEX_HOME=old", "OPENAI_API_KEY=old"}); !slices.Equal(env, []string{"CODEX_HOME=" + home, "CODEX_SQLITE_HOME=" + shared}) {
		t.Fatal("双目录环境错误")
	}
	for range 2 {
		if err := prepareCodexOverlay(home, shared); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range codexOverlayDirs {
		a, err := os.Stat(filepath.Join(home, name))
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.Stat(filepath.Join(shared, name))
		if err != nil || !os.SameFile(a, b) {
			t.Fatal(name)
		}
	}
	for name, want := range map[string]string{"auth.json": "private", "config.toml": "private config"} {
		got, err := os.ReadFile(filepath.Join(home, name))
		if err != nil || string(got) != want {
			t.Fatal(name)
		}
	}
	if checkCodexOverlay(home, home) == nil || checkCodexOverlay(home, t.TempDir()) == nil {
		t.Fatal("未拦截目录冲突")
	}
	other := t.TempDir()
	if err := os.Link(filepath.Join(shared, "auth.json"), filepath.Join(other, "auth.json")); err != nil {
		t.Fatal(err)
	}
	if checkCodexOverlay(other, shared) == nil {
		t.Fatal("未拦截共享凭证")
	}
}
func TestCodexOverlayEdit(t *testing.T) {
	dir, home, shared := t.TempDir(), t.TempDir(), t.TempDir()
	s := chatStore{file: filepath.Join(dir, "history.json"), jobs: agentSessions{}}
	p := agentProfile{Name: "external", Home: home, ConfigHome: shared}
	if err := s.profileChange("addProfile", p); err != nil {
		t.Fatal(err)
	}
	if err := prepareCodexOverlay(home, shared); err != nil {
		t.Fatal(err)
	}
	s.jobs[1] = &agentJob{profile: p.Name}
	p.ConfigHome = t.TempDir()
	if s.profileChange("saveProfile", p) == nil {
		t.Fatal("运行中允许切换目录")
	}
	delete(s.jobs, 1)
	p.ConfigHome = home
	if s.profileChange("saveProfile", p) == nil {
		t.Fatal("accepted invalid config")
	}
	if err := checkCodexOverlay(home, shared); err != nil {
		t.Fatal(err)
	}
	for _, name := range codexOverlayDirs {
		if _, err := os.Stat(filepath.Join(home, name)); err != nil {
			t.Fatal(err)
		}
	}
	p.ConfigHome = t.TempDir()
	if err := s.profileChange("saveProfile", p); err != nil {
		t.Fatal(err)
	}
	if err := prepareCodexOverlay(home, p.ConfigHome); err != nil {
		t.Fatal(err)
	}
	p.Home = t.TempDir()
	if err := s.profileChange("saveProfile", p); err != nil {
		t.Fatal(err)
	}
	saved, err := loadProfiles(filepath.Join(dir, "codex-profiles.json"))
	if err != nil || len(saved) != 1 || saved[0].Home != p.Home || saved[0].ConfigHome != p.ConfigHome {
		t.Fatal(saved, err)
	}
	p.Home = p.ConfigHome
	if s.profileChange("saveProfile", p) == nil {
		t.Fatal("accepted overlapping paths")
	}
}
