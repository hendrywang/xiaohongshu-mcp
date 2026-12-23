package update

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// 目录约定与 packaging/start.command、start.bat 中的回退逻辑一致，修改时需同步。
// pending 存在表示新版本尚未启动成功；failed 表示上次更新已被启动脚本回退。
const (
	stateDir    = ".update"
	pendingFile = "pending"
	failedFile  = "failed"
)

func binaryName(goos string) string {
	if goos == "windows" {
		return "xiaohongshu-mcp.exe"
	}
	return "xiaohongshu-mcp"
}

// updateItems 列出更新会替换的内容。不含启动脚本：它正在运行，Windows 的 cmd 边读边执行，中途替换会错乱。
func updateItems(goos string) []string {
	return []string{binaryName(goos), filepath.Join("web", "dist"), "README.txt", "LICENSE"}
}

// extract 解压更新包并确认必要文件齐全。
func extract(archive, dst, goos string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, zf := range zr.File {
		name := filepath.FromSlash(zf.Name)
		if !filepath.IsLocal(name) {
			return fmt.Errorf("更新包含非法路径: %s", zf.Name)
		}
		target := filepath.Join(dst, name)
		if zf.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if !zf.Mode().IsRegular() {
			return fmt.Errorf("更新包含不支持的文件类型: %s", zf.Name)
		}
		if err := extractFile(zf, target); err != nil {
			return err
		}
	}
	binary := filepath.Join(dst, binaryName(goos))
	for _, path := range []string{binary, filepath.Join(dst, "web", "dist", "index.html")} {
		if _, err := os.Stat(path); err != nil {
			return fmt.Errorf("更新包不完整: %w", err)
		}
	}
	return os.Chmod(binary, 0o755)
}

func extractFile(zf *zip.File, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	in, err := zf.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(target)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}

// install 用 staged 中的内容替换 root 下的旧版本，旧内容移入备份。中途失败时恢复原状。
func install(root, staged, goos string) (err error) {
	state := filepath.Join(root, stateDir)
	backup := filepath.Join(state, "backup")
	pending := filepath.Join(state, pendingFile)
	if err := os.RemoveAll(backup); err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Join(state, failedFile)); err != nil {
		return err
	}
	if err := os.WriteFile(pending, nil, 0o644); err != nil {
		return err
	}

	var undo []func() error
	defer func() {
		if err == nil {
			return
		}
		for i := len(undo) - 1; i >= 0; i-- {
			if undoErr := undo[i](); undoErr != nil {
				// 保留 pending，由启动脚本在下次启动时恢复。
				err = fmt.Errorf("%w；恢复旧版本失败，请重新启动程序: %v", err, undoErr)
				return
			}
		}
		_ = os.Remove(pending)
	}()

	move := func(from, to string) error {
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		if err := renameWithRetry(from, to); err != nil {
			return err
		}
		undo = append(undo, func() error { return renameWithRetry(to, from) })
		return nil
	}
	for _, item := range updateItems(goos) {
		source, target := filepath.Join(staged, item), filepath.Join(root, item)
		if _, err := os.Stat(source); os.IsNotExist(err) {
			continue
		}
		if _, err := os.Stat(target); err == nil {
			// Windows 不能覆盖运行中的程序，但可以把它改名移走。
			if err := move(target, filepath.Join(backup, item)); err != nil {
				return fmt.Errorf("备份 %s 失败: %w", item, err)
			}
		}
		if err := move(source, target); err != nil {
			return fmt.Errorf("替换 %s 失败: %w", item, err)
		}
	}
	return nil
}

// renameWithRetry 应对 Windows 上杀毒软件扫描或文件正被读取造成的短暂占用。
func renameWithRetry(from, to string) error {
	var err error
	for range 20 {
		if err = os.Rename(from, to); err == nil {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return err
}

// confirm 在新版本启动成功后调用，取消回退。updated 表示刚完成更新，需要清理临时文件。
func confirm(root string) (updated bool, err error) {
	err = os.Remove(filepath.Join(root, stateDir, pendingFile))
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}

// cleanup 删除更新的临时文件。Windows 上刚退出的旧程序会被短暂锁住，因此需要重试。
func cleanup(root string) error {
	var err error
	for range 20 {
		if err = os.RemoveAll(filepath.Join(root, stateDir)); err == nil {
			return nil
		}
		time.Sleep(time.Second)
	}
	return err
}
