package mobiletext

import "testing"

func TestPaths(t *testing.T) {
	for _, tc := range []struct{ root, input, want string }{
		{`D:\My Project`, "[入口](/d:/My Project/src/main.go:20)", "[入口](src/main.go:20)"},
		{`D:\My Project`, "修改 D:\\My Project\\src\\main.go，完成", "修改 src/main.go，完成"},
		{`D:\My Project`, "`D:\\My Project`", "`.`"},
		{`D:\repo`, "[文件](file:///D:/repo/doc/a.md#L2)", "[文件](doc/a.md#L2)"},
		{`D:\repo`, `D:\repo-copy\private\a.go:1:2`, "a.go:1:2"},
		{"", `C:\Users\Alice Smith\private\a.go 已完成`, "a.go 已完成"},
		{"", `\\host\share\private\a.go`, "a.go"},
		{"/srv/repo", "**/srv/repo/src/app.ts** 已完成", "**src/app.ts** 已完成"},
		{"/srv/repo", "/srv/repo/../private/key.txt.", "key.txt."},
		{"/srv/repo", "/home/private/.env 和 /home/private/dir", "[路径] 和 [路径]"},
		{"", "a/b、src/lib/a.go 和 https://example.com/a/b?q=1", "a/b、src/lib/a.go 和 https://example.com/a/b?q=1"},
		{"", "1/2 | x / y | 通过", "1/2 | x / y | 通过"},
	} {
		if got := Paths(tc.input, tc.root); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.input, got, tc.want)
		}
	}
}
