//go:build !darwin && !windows

package main

// preventSleep 服务器与容器环境不处理休眠。
func preventSleep() error { return nil }
