// release 是发版工具，由 scripts/release.sh 调用。
package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/xpzouying/xiaohongshu-mcp/update"
)

const gitcodeAPI = "https://api.gitcode.com/api/v5/repos/" + update.Repo

// 更新包文件名，键为 GOOS。
var updatePackages = map[string]string{
	"darwin":  "xhs-studio-update-macos.zip",
	"windows": "xhs-studio-update-windows-x64.zip",
}

func main() {
	keyPath := flag.String("key", filepath.Join(".secret", "update_signing_key"), "签名私钥路径")
	dir := flag.String("dir", filepath.Join("bin", "release"), "安装包目录")
	version := flag.String("version", "", "版本号 vX.Y.Z")
	notes := flag.String("notes", "", "更新说明")
	flag.Parse()

	var err error
	switch command := flag.Arg(0); command {
	case "keygen":
		err = keygen(*keyPath)
	case "sign":
		err = sign(*keyPath, *dir, *version, *notes)
	case "publish":
		err = publish(*dir, *version, *notes)
	default:
		err = fmt.Errorf("未知命令 %q，可用: keygen、sign、publish", command)
	}
	if err != nil {
		logrus.Fatal(err)
	}
}

// keygen 生成签名密钥。已存在时拒绝覆盖：换掉私钥后，旧版本将无法再验证更新。
func keygen(path string) error {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.WriteString(base64.StdEncoding.EncodeToString(priv.Seed()) + "\n"); err != nil {
		return err
	}
	fmt.Println(base64.StdEncoding.EncodeToString(pub))
	return f.Close()
}

func sign(keyPath, dir, version, notes string) error {
	if !update.ValidVersion(version) {
		return fmt.Errorf("版本号应为 vX.Y.Z: %q", version)
	}
	encoded, err := os.ReadFile(keyPath)
	if err != nil {
		return fmt.Errorf("读取签名私钥失败: %w", err)
	}
	seed, err := base64.StdEncoding.DecodeString(string(bytes.TrimSpace(encoded)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return fmt.Errorf("签名私钥格式无效")
	}

	manifest := update.Manifest{Version: version, Notes: notes, Packages: map[string]update.Package{}}
	for goos, name := range updatePackages {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		manifest.Packages[goos] = update.Package{File: name, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data))}
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	signature := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(ed25519.NewKeyFromSeed(seed), data)))
	// 私钥与程序内置公钥不匹配时，发出去的更新会被所有用户拒绝，必须在此拦下。
	if _, err := update.ParseManifest(data, signature); err != nil {
		return fmt.Errorf("签名自检失败，私钥可能与程序内置公钥不匹配: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, update.ManifestName), data, 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, update.SignatureName), signature, 0o644)
}

func publish(dir, version, notes string) error {
	token := os.Getenv("GITCODE_TOKEN")
	if token == "" {
		return fmt.Errorf("缺少 GITCODE_TOKEN")
	}
	if notes == "" {
		notes = version
	}
	if current, err := update.Latest(context.Background()); err == nil && current.Version == version {
		return fmt.Errorf("%s 已经发布过，请使用更高的版本号", version)
	}
	if err := createRelease(token, version, notes); err != nil {
		return err
	}

	// 完整安装包较大，传不上去不影响自动更新。
	for _, name := range []string{"xhs-studio-macos.zip", "xhs-studio-windows-x64.zip"} {
		if err := upload(token, version, filepath.Join(dir, name)); err != nil {
			logrus.Warnf("完整安装包 %s 上传失败，请另行分发: %v", name, err)
		}
	}
	// 清单在更新包之后上传：客户端看到清单时，更新包必须已经就绪。
	names := []string{updatePackages["darwin"], updatePackages["windows"], update.SignatureName, update.ManifestName}
	for _, name := range names {
		if err := upload(token, version, filepath.Join(dir, name)); err != nil {
			return fmt.Errorf("上传 %s 失败: %w", name, err)
		}
	}

	if err := publishLatest(token, dir, version); err != nil {
		return fmt.Errorf("更新 %s 失败: %w", update.LatestName, err)
	}

	// 仓库文件有数分钟缓存，用户端看到新版本会稍有延迟。
	for range 40 {
		if current, err := update.Latest(context.Background()); err == nil && current.Version == version {
			logrus.Infof("已发布 %s", version)
			return nil
		}
		time.Sleep(10 * time.Second)
	}
	return fmt.Errorf("已上传 %s，但公开地址仍未更新，请稍后确认", version)
}

// publishLatest 更新仓库中的最新版本文件。所有附件就绪后才能调用，此后用户即可看到新版本。
func publishLatest(token, dir, version string) error {
	manifest, err := os.ReadFile(filepath.Join(dir, update.ManifestName))
	if err != nil {
		return err
	}
	signature, err := os.ReadFile(filepath.Join(dir, update.SignatureName))
	if err != nil {
		return err
	}
	latest, err := json.MarshalIndent(update.SignedManifest{Manifest: manifest, Signature: string(signature)}, "", "  ")
	if err != nil {
		return err
	}

	endpoint := gitcodeAPI + "/contents/" + update.LatestName
	request := map[string]string{
		"content": base64.StdEncoding.EncodeToString(latest), "message": "发布 " + version, "branch": "main",
	}
	method := http.MethodPost
	// 文件已存在时必须带上它的 sha 才能更新。
	if data, err := call(token, http.MethodGet, endpoint+"?ref=main", nil); err == nil {
		var existing struct {
			SHA string `json:"sha"`
		}
		if err := json.Unmarshal(data, &existing); err != nil {
			return err
		}
		method, request["sha"] = http.MethodPut, existing.SHA
	} else if !strings.Contains(err.Error(), "HTTP 404") {
		return err
	}
	body, err := json.Marshal(request)
	if err != nil {
		return err
	}
	_, err = call(token, method, endpoint, body)
	return err
}

// createRelease 创建发布。同名发布已存在时直接沿用，便于上传中断后重新运行。
func createRelease(token, version, notes string) error {
	var branches, releases []struct {
		TagName string `json:"tag_name"`
	}
	for endpoint, target := range map[string]any{"/branches": &branches, "/releases": &releases} {
		data, err := call(token, http.MethodGet, gitcodeAPI+endpoint, nil)
		if err != nil {
			return fmt.Errorf("读取仓库信息失败: %w", err)
		}
		if err := json.Unmarshal(data, target); err != nil {
			return fmt.Errorf("解析仓库信息失败: %w", err)
		}
	}
	if len(branches) == 0 {
		return fmt.Errorf("发布仓库还是空的，请先在 GitCode 网页上添加一个 README 文件")
	}
	for _, release := range releases {
		if release.TagName == version {
			logrus.Infof("发布 %s 已存在，继续上传", version)
			return nil
		}
	}

	body, err := json.Marshal(map[string]string{
		"tag_name": version, "name": version, "body": notes, "release_status": "latest",
	})
	if err != nil {
		return err
	}
	if _, err := call(token, http.MethodPost, gitcodeAPI+"/releases", body); err != nil {
		return fmt.Errorf("创建发布失败: %w", err)
	}
	return nil
}

func upload(token, version, path string) error {
	name := filepath.Base(path)
	logrus.Infof("上传 %s", name)
	data, err := call(token, http.MethodGet,
		gitcodeAPI+"/releases/"+url.PathEscape(version)+"/upload_url?file_name="+url.QueryEscape(name), nil)
	if err != nil {
		return err
	}
	var target struct {
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
	}
	if err := json.Unmarshal(data, &target); err != nil || target.URL == "" {
		return fmt.Errorf("获取上传地址失败")
	}

	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPut, target.URL, f)
	if err != nil {
		return err
	}
	req.ContentLength = info.Size()
	for key, value := range target.Headers {
		req.Header.Set(key, value)
	}
	_, err = do(req, 30*time.Minute)
	return err
}

func call(token, method, endpoint string, body []byte) ([]byte, error) {
	req, err := http.NewRequest(method, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	// 令牌放在请求头而不是网址里，避免随报错信息泄露。
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	return do(req, time.Minute)
}

func do(req *http.Request, timeout time.Duration) ([]byte, error) {
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, data)
	}
	return data, nil
}
