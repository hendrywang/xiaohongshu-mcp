package update

import (
	"archive/zip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewer(t *testing.T) {
	assert.True(t, newer("v1.10.0", "v1.9.9"))
	assert.False(t, newer("v1.0.0", "v1.0.0"))
	assert.False(t, newer("v1.0.0", "v1.0.1"), "不允许降级")
	assert.False(t, newer("v1.0.0", "dev"))
	assert.False(t, newer("v01.0.0", "v0.0.1"))
}

// writeZip 生成更新包，files 为路径到内容。
func writeZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	require.NoError(t, err)
	zw := zip.NewWriter(f)
	for name, content := range files {
		w, err := zw.Create(name)
		require.NoError(t, err)
		_, err = w.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	require.NoError(t, f.Close())
}

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
}

func assertFile(t *testing.T, want string, parts ...string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(parts...))
	require.NoError(t, err)
	assert.Equal(t, want, string(data))
}

// serveRelease 用临时密钥搭建发布服务。
func serveRelease(t *testing.T, m Manifest, archive []byte, tamper func(manifest []byte) []byte) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	manifest, err := json.Marshal(m)
	require.NoError(t, err)
	signature := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, manifest))
	if tamper != nil {
		manifest = tamper(manifest)
	}

	latest, err := json.Marshal(SignedManifest{Manifest: manifest, Signature: signature})
	require.NoError(t, err)

	mux := http.NewServeMux()
	mux.HandleFunc("/raw/"+LatestName, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(latest) })
	mux.HandleFunc("/dl/"+m.Version+"/pkg.zip", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(archive) })
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	oldRaw, oldDownload, oldKey := rawBase, downloadBase, publicKey
	rawBase, downloadBase, publicKey = server.URL+"/raw", server.URL+"/dl", base64.StdEncoding.EncodeToString(pub)
	t.Cleanup(func() { rawBase, downloadBase, publicKey = oldRaw, oldDownload, oldKey })
}

func newTestUpdater(t *testing.T, busy func() bool) (*Updater, chan struct{}) {
	t.Helper()
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"xiaohongshu-mcp.exe": "old", "web/dist/index.html": "old page", "web/dist/old.js": "old",
		"cookies.json": "session", "start.bat": "script", ".update/failed": "",
	})
	restarted := make(chan struct{}, 1)
	u := &Updater{root: root, goos: "windows", busy: busy, restart: func() { restarted <- struct{}{} }}
	u.status = Status{Enabled: true, Current: "v1.0.0", State: StateIdle}
	return u, restarted
}

func testPackage(t *testing.T) ([]byte, Manifest) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pkg.zip")
	writeZip(t, path, map[string]string{"xiaohongshu-mcp.exe": "new", "web/dist/index.html": "new page"})
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	sum := sha256.Sum256(data)
	return data, Manifest{Version: "v1.1.0", Notes: "说明", Packages: map[string]Package{
		"windows": {File: "pkg.zip", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data))},
	}}
}

func TestUpdateReplacesProgramAndKeepsUserData(t *testing.T) {
	archive, manifest := testPackage(t)
	serveRelease(t, manifest, archive, nil)
	busyCalls := 0
	u, restarted := newTestUpdater(t, func() bool { busyCalls++; return busyCalls == 1 })

	require.NoError(t, u.Check(context.Background()))
	assert.Equal(t, "v1.1.0", u.Status().Latest)
	require.NoError(t, u.Apply())
	select {
	case <-restarted:
	case <-time.After(20 * time.Second):
		t.Fatalf("更新未完成: %+v", u.Status())
	}

	assert.Equal(t, 2, busyCalls, "忙碌时应等待")
	assertFile(t, "new", u.root, "xiaohongshu-mcp.exe")
	assertFile(t, "new page", u.root, "web", "dist", "index.html")
	assert.NoFileExists(t, filepath.Join(u.root, "web", "dist", "old.js"))
	assertFile(t, "session", u.root, "cookies.json")
	assertFile(t, "script", u.root, "start.bat")
	assert.FileExists(t, filepath.Join(u.root, stateDir, pendingFile), "启动成功前应保留回退标记")
	assert.NoFileExists(t, filepath.Join(u.root, stateDir, failedFile), "新的更新应清除上次的失败标记")
	assertFile(t, "old", u.root, stateDir, "backup", "xiaohongshu-mcp.exe")

	updated, err := confirm(u.root)
	require.NoError(t, err)
	assert.True(t, updated)
	require.NoError(t, cleanup(u.root))
	assert.NoDirExists(t, filepath.Join(u.root, stateDir))
}

func TestCheckRejectsTamperedManifest(t *testing.T) {
	archive, manifest := testPackage(t)
	serveRelease(t, manifest, archive, func(b []byte) []byte { return append(b, ' ') })
	u, _ := newTestUpdater(t, func() bool { return false })

	assert.ErrorContains(t, u.Check(context.Background()), "签名")
	assert.Error(t, u.Apply())
}

func TestApplyRejectsReplacedPackage(t *testing.T) {
	archive, manifest := testPackage(t)
	archive[len(archive)/2] ^= 0xff
	serveRelease(t, manifest, archive, nil)
	u, _ := newTestUpdater(t, func() bool { return false })
	require.NoError(t, u.Check(context.Background()))

	assert.ErrorContains(t, u.apply(u.release), "校验失败")
	assertFile(t, "old", u.root, "xiaohongshu-mcp.exe")
}

func TestExtractRejectsPathTraversal(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "bad.zip")
	writeZip(t, archive, map[string]string{"../evil": "x"})
	assert.ErrorContains(t, extract(archive, t.TempDir(), "windows"), "非法路径")
}

func TestInstallRestoresOnFailure(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("依赖目录权限制造失败")
	}
	u, _ := newTestUpdater(t, nil)
	staged := filepath.Join(u.root, stateDir, "new")
	writeTree(t, staged, map[string]string{"xiaohongshu-mcp.exe": "new", "web/dist/index.html": "new page"})
	// 新版 web/dist 所在目录只读，无法移出，使第二项替换失败。
	readOnly := filepath.Join(staged, "web")
	require.NoError(t, os.Chmod(readOnly, 0o555))
	t.Cleanup(func() { _ = os.Chmod(readOnly, 0o755) })

	require.Error(t, install(u.root, staged, "windows"))
	assertFile(t, "old", u.root, "xiaohongshu-mcp.exe")
	assertFile(t, "old page", u.root, "web", "dist", "index.html")
	assert.NoFileExists(t, filepath.Join(u.root, stateDir, pendingFile))
}

func TestCheckRequiresPackagedLaunch(t *testing.T) {
	u := New("dev", nil, nil)
	assert.False(t, u.Status().Enabled)
	assert.ErrorContains(t, u.Check(context.Background()), "不支持自动更新")
}

func TestLatestWithoutRelease(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	old := rawBase
	rawBase = server.URL
	t.Cleanup(func() { rawBase = old })

	_, err := Latest(context.Background())
	assert.ErrorIs(t, err, errNoRelease)
}
