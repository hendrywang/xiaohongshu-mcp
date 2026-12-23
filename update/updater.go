package update

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/sirupsen/logrus"
)

// RestartExitCode 通知启动脚本重新运行程序，需与 packaging 中的脚本一致。
const RestartExitCode = 75

const checkInterval = 6 * time.Hour

// 更新状态。
const (
	StateIdle        = "idle"
	StateDownloading = "downloading"
	StateWaiting     = "waiting" // 已下载，等待任务结束
	StateRestarting  = "restarting"
	StateFailed      = "failed"
)

// Status 是提供给前端的更新状态。
type Status struct {
	Enabled    bool   `json:"enabled"`
	Current    string `json:"current"`
	Latest     string `json:"latest,omitempty"` // 仅在有新版本时返回
	Notes      string `json:"notes,omitempty"`
	State      string `json:"state"`
	Progress   int    `json:"progress"`
	Error      string `json:"error,omitempty"`
	RolledBack bool   `json:"rolled_back"` // 上次更新启动失败，已退回旧版
}

// Updater 管理一次程序运行期间的更新。
type Updater struct {
	root    string
	goos    string
	busy    func() bool
	restart func()

	mu      sync.Mutex
	status  Status
	release *Manifest
}

// New 创建 Updater。仅当由免安装包的启动脚本运行（XHS_SELF_UPDATE=1）且为正式版本时启用。
func New(version string, busy func() bool, restart func()) *Updater {
	u := &Updater{goos: runtime.GOOS, busy: busy, restart: restart}
	u.status = Status{Current: version, State: StateIdle}
	exe, err := os.Executable()
	if err != nil || os.Getenv("XHS_SELF_UPDATE") != "1" || !ValidVersion(version) {
		return u
	}
	u.root = filepath.Dir(exe)
	u.status.Enabled = true
	_, err = os.Stat(filepath.Join(u.root, stateDir, failedFile))
	u.status.RolledBack = err == nil
	return u
}

// Started 在服务开始监听后调用：确认本版本可用，并开始定期检查更新。
func (u *Updater) Started() {
	if !u.status.Enabled {
		return
	}
	updated, err := confirm(u.root)
	if err != nil {
		logrus.Errorf("确认更新失败，下次启动会退回旧版本: %v", err)
	}
	go func() {
		// 先清理再检查：检查到新版本后才可能开始下一次更新，不会误删正在下载的文件。
		if updated {
			if err := cleanup(u.root); err != nil {
				logrus.Warnf("清理更新文件失败: %v", err)
			}
		}
		for {
			if err := u.Check(context.Background()); err != nil {
				logrus.Warnf("检查更新失败: %v", err)
			}
			time.Sleep(checkInterval)
		}
	}()
}

// Status 返回当前状态。
func (u *Updater) Status() Status {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.status
}

func (u *Updater) set(fn func(*Status)) {
	u.mu.Lock()
	defer u.mu.Unlock()
	fn(&u.status)
}

// Check 立即查询一次新版本，结果通过 Status 返回。
func (u *Updater) Check(ctx context.Context) error {
	if !u.status.Enabled {
		return fmt.Errorf("当前运行方式不支持自动更新，请使用免安装包启动")
	}
	release, err := Latest(ctx)
	if errors.Is(err, errNoRelease) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, ok := release.Packages[u.goos]; !ok || !newer(release.Version, u.status.Current) {
		return nil
	}

	u.mu.Lock()
	defer u.mu.Unlock()
	if u.inProgress() {
		return nil
	}
	u.release = release
	u.status.Latest = release.Version
	u.status.Notes = release.Notes
	return nil
}

func (u *Updater) inProgress() bool {
	return u.status.State != StateIdle && u.status.State != StateFailed
}

// Apply 在后台下载并安装新版本，进度通过 Status 查询。
func (u *Updater) Apply() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.release == nil {
		return fmt.Errorf("当前没有可用的更新")
	}
	if u.inProgress() {
		return nil
	}
	u.status.State, u.status.Progress, u.status.Error = StateDownloading, 0, ""
	go func(release *Manifest) {
		if err := u.apply(release); err != nil {
			logrus.Errorf("更新失败: %v", err)
			u.set(func(s *Status) { s.State, s.Error = StateFailed, err.Error() })
			return
		}
		u.set(func(s *Status) { s.State = StateRestarting })
		logrus.Infof("已更新到 %s，正在重启", release.Version)
		u.restart()
	}(u.release)
	return nil
}

func (u *Updater) apply(release *Manifest) error {
	state := filepath.Join(u.root, stateDir)
	staged := filepath.Join(state, "new")
	archive := filepath.Join(state, "update.zip")
	if err := os.RemoveAll(staged); err != nil {
		return err
	}
	if err := os.MkdirAll(staged, 0o755); err != nil {
		return fmt.Errorf("程序所在文件夹不可写: %w", err)
	}
	defer os.Remove(archive)

	err := release.download(context.Background(), release.Packages[u.goos], archive, func(percent int) {
		u.set(func(s *Status) { s.Progress = percent })
	})
	if err != nil {
		return err
	}
	if err := extract(archive, staged, u.goos); err != nil {
		return fmt.Errorf("解压更新包失败: %w", err)
	}

	for u.busy() {
		u.set(func(s *Status) { s.State = StateWaiting })
		time.Sleep(2 * time.Second)
	}
	return install(u.root, staged, u.goos)
}
