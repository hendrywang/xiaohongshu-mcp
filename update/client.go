package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

var (
	errNoRelease = errors.New("没有可用的发布版本")
	errNotFound  = errors.New("更新服务器上没有该文件")
)

// Latest 查询最新版本并验证签名，尚无发布时返回 errNoRelease。
// 只使用文件直链：GitCode 的匿名 API 由全平台共用限额，经常返回 429。
func Latest(ctx context.Context) (*Manifest, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	body, err := fetch(ctx, rawBase+"/"+LatestName)
	if errors.Is(err, errNotFound) {
		return nil, errNoRelease
	}
	if err != nil {
		return nil, err
	}
	var signed SignedManifest
	if err := json.Unmarshal(body, &signed); err != nil {
		return nil, fmt.Errorf("解析更新清单失败: %w", err)
	}
	return ParseManifest(signed.Manifest, []byte(signed.Signature))
}

func fetch(ctx context.Context, url string) ([]byte, error) {
	resp, err := get(ctx, url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

func get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errNotFound
	}
	return nil, fmt.Errorf("更新服务器返回 HTTP %d", resp.StatusCode)
}

// download 下载更新包并校验大小与 SHA256。
func (m *Manifest) download(ctx context.Context, pkg Package, dst string, progress func(percent int)) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	resp, err := get(ctx, downloadBase+"/"+m.Version+"/"+pkg.File)
	if err != nil {
		return fmt.Errorf("下载更新包失败: %w", err)
	}
	defer resp.Body.Close()

	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	hash := sha256.New()
	counter := &progressWriter{total: pkg.Size, report: progress}
	// 多读 1 字节，用于发现超出声明大小的内容。
	n, err := io.Copy(io.MultiWriter(f, hash, counter), io.LimitReader(resp.Body, pkg.Size+1))
	if err != nil {
		return fmt.Errorf("下载更新包失败: %w", err)
	}
	if n != pkg.Size || !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), pkg.SHA256) {
		return fmt.Errorf("更新包校验失败，请重试")
	}
	return f.Close()
}

type progressWriter struct {
	total, done int64
	report      func(percent int)
}

func (w *progressWriter) Write(p []byte) (int, error) {
	w.done += int64(len(p))
	if w.total > 0 {
		w.report(int(min(100, w.done*100/w.total)))
	}
	return len(p), nil
}
