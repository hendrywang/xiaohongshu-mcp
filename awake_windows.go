package main

import (
	"runtime"

	"golang.org/x/sys/windows"
)

// preventSleep 在程序运行期间阻止系统因空闲而休眠，不影响屏幕熄灭。
func preventSleep() error {
	const (
		esSystemRequired = 0x00000001
		esContinuous     = 0x80000000
	)
	result := make(chan error, 1)
	go func() {
		// 该状态属于调用它的系统线程，线程退出即失效，因此需要一直占住。
		runtime.LockOSThread()
		proc := windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadExecutionState")
		if previous, _, err := proc.Call(esContinuous | esSystemRequired); previous == 0 {
			result <- err
			return
		}
		result <- nil
		select {}
	}()
	return <-result
}
