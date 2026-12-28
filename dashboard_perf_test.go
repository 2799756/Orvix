package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func desktopAssetRequest(path, encoding string) *http.Request {
	r := httptest.NewRequest("GET", "http://127.0.0.1:8080/"+path, nil)
	r.AddCookie(&http.Cookie{Name: "orvix_session", Value: "test"})
	r.Header.Set("Accept-Encoding", encoding)
	return r
}

func BenchmarkDesktopAssets(b *testing.B) {
	d := dashboard{port: "8080", sessionToken: "test"}
	for _, name := range []string{"ui.js", "ui.css", "heic.js"} {
		b.Run(name, func(b *testing.B) {
			r := desktopAssetRequest(name, "gzip, deflate, br")
			for b.Loop() {
				w := httptest.NewRecorder()
				d.ServeHTTP(w, r)
				if w.Code != 200 {
					b.Fatal(w.Code)
				}
			}
		})
	}
}

func TestDesktopAssetEncoding(t *testing.T) {
	d := dashboard{port: "8080", sessionToken: "test"}
	for _, name := range []string{"ui.js", "ui.css", "heic.js"} {
		want, err := os.ReadFile("workbench/assets/" + name)
		if err != nil {
			t.Fatal(err)
		}
		for encoding, packed := range map[string]bool{"": false, "br, gzip;q=0": false, "gzip, deflate, br": true, "GZIP": true} {
			w := httptest.NewRecorder()
			d.ServeHTTP(w, desktopAssetRequest(name, encoding))
			if w.Code != 200 || (w.Header().Get("Content-Encoding") == "gzip") != packed || w.Header().Get("Vary") != "Accept-Encoding" {
				t.Fatal(name, encoding, w.Code, w.Header())
			}
			got := w.Body.Bytes()
			if packed {
				z, err := gzip.NewReader(w.Body)
				if err != nil {
					t.Fatal(err)
				}
				got, err = io.ReadAll(z)
				z.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
			if !bytes.Equal(got, want) {
				t.Fatal(name, encoding)
			}
		}
	}
}

func TestStreamGrowth(t *testing.T) {
	var s chatSession
	chunk := strings.Repeat("流", 21) + "!"
	for range 2048 {
		s.appendPartial(chunk)
	}
	first := s.Partial
	s.appendPartial("结束")
	if first != strings.Repeat(chunk, 2048) || s.Partial != first+"结束" {
		t.Fatal("流式内容不完整")
	}
}

// 快速排除只能省略原规则判为普通信息的日志。
func TestLogDiagnosticFilter(t *testing.T) {
	for _, line := range []string{
		"GET /api/user/124 HTTP/1.1 200 OK 125ms", "0 warnings, 0 errors", "ready", "下载失败", "发生异常", "有错误", "警告",
		"task Err!", "thread FATAL", "level severe", "got Panic", "remote Critical", "build failure", "run Failed",
		"Caused by: timeout", "Traceback (most recent call last)", "unhandled IOException", "bad SyntaxError", "ERRor", "test WARNING",
		strings.Repeat("a", 600) + " failed", "[warn] request", "error_count=0", "GET /error HTTP/1.1 200",
	} {
		level, _ := classifyImplicitLog(line)
		if !mayHaveLogDiagnostic(line) && level != "info" {
			t.Fatal(line, level)
		}
	}
}
