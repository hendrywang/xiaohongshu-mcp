//go:build !windows

package browser

// killChildrenOnExit 其他平台由 leakless 负责清理。
func killChildrenOnExit() {}
