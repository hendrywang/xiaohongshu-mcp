package main

import (
	"os"
	"os/exec"
	"strconv"
)

// preventSleep 在程序运行期间阻止系统因空闲而休眠，不影响屏幕熄灭。
// caffeinate 会随本进程一起退出，异常退出时也不会残留。
func preventSleep() error {
	cmd := exec.Command("/usr/bin/caffeinate", "-i", "-w", strconv.Itoa(os.Getpid()))
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
