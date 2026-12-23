package browser

import (
	"sync"
	"unsafe"

	"github.com/sirupsen/logrus"
	"golang.org/x/sys/windows"
)

// killChildrenOnExit 让系统在本进程退出时（包括直接关闭窗口）一并结束浏览器。
var killChildrenOnExit = sync.OnceFunc(func() {
	if err := assignKillOnCloseJob(); err != nil {
		logrus.Warnf("设置浏览器自动清理失败，异常退出后可能残留浏览器进程: %v", err)
	}
})

func assignKillOnCloseJob() error {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
			LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
		},
	}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		_ = windows.CloseHandle(job)
		return err
	}
	if err := windows.AssignProcessToJobObject(job, windows.CurrentProcess()); err != nil {
		_ = windows.CloseHandle(job)
		return err
	}
	// 句柄有意不关闭：它随进程退出而关闭，正是触发清理的时机。
	return nil
}
