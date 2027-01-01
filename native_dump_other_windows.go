//go:build windows && !amd64

package main

// 其他架构仅使用系统顶层异常筛选器。
func installDumpContinueHandler(uintptr) error { return nil }
