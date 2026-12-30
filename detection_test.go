package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIncompleteMavenWrapper(t *testing.T) {
	d := t.TempDir()
	writeMavenFile(t, d, "pom.xml", "<project/>")
	writeMavenFile(t, d, "mvnw.cmd", "@echo off")
	bin := t.TempDir()
	writeMavenFile(t, bin, "mvn.cmd", "@echo off")
	t.Setenv("PATH", bin)
	p := new(App).Detect(d)
	if p.Tasks[0].Command != "mvn spring-boot:run" {
		t.Error(p.Tasks)
	}
	p.Tasks[0].Command = "mvnw.cmd spring-boot:run"
	p.Tasks[1].Command = "mvnw.cmd compile"
	p.Tasks[2].Command = "mvnw.cmd -Pcustom package"
	p.upgradeMavenStart()
	if p.Tasks[0].Command != "mvn spring-boot:run" || p.Tasks[1].Command != "mvn compile" || p.Tasks[2].Command != "mvnw.cmd -Pcustom package" {
		t.Fatal(p.Tasks)
	}
}

func TestWebpackWebsite(t *testing.T) {
	d := t.TempDir()
	writeMavenFile(t, d, "package.json", `{"scripts":{"dev":"webpack --mode development"}}`)
	p := new(App).Detect(d)
	p.Tasks[0].Service = true
	p.Tasks[0].Name = "启动前端"
	p.Scripts["dev"] = p.Tasks[0]
	writeMavenFile(t, d, "www/package.json", `{"scripts":{"serve":"browser-sync start"}}`)
	custom := p
	custom.Tasks = append([]Task(nil), p.Tasks...)
	custom.Tasks[0].Command = "npm run dev -- --watch"
	custom.upgradeWebpackStart()
	if custom.Tasks[0].Dir != "" || len(custom.Tasks) != 1 {
		t.Fatal(custom.Tasks)
	}
	legacy := p
	legacy.upgradeWebpackStart()
	legacy.upgradeWebpackStart()
	if len(legacy.Tasks) != 2 || legacy.Tasks[0].Dir != "www" || legacy.Tasks[1].Service {
		t.Fatal(legacy.Tasks)
	}
	a := &App{projects: []Project{p}, file: filepath.Join(t.TempDir(), "projects.json")}
	syncScriptsForTest(t, a)
	site := a.projects[0].Tasks[0]
	if site.ID != p.Tasks[0].ID || !site.Service || site.Dir != "www" || site.Command != "npm run serve" {
		t.Fatal(site)
	}
	data, err := os.ReadFile(a.file)
	var saved []Project
	if err != nil || decodeProjects(data, &saved) != nil || len(saved) != 1 {
		t.Fatal("load saved projects", err)
	}
	saved[0].upgradeWebpackStart()
	a.projects = saved
	if saved[0].Tasks[0].Dir != "www" || syncScriptsForTest(t, a) {
		t.Fatal(saved[0].Tasks)
	}
	writeMavenFile(t, d, "package.json", `{"scripts":{"dev":"webpack serve --mode development"}}`)
	if got := a.Detect(d).Tasks[0]; got.Dir != "" || got.Command != "npm run dev" {
		t.Fatal(got)
	}
}
