#!/bin/bash
# 生成 macOS / Windows 免安装包和自动更新包，输出到 bin/release/。只能在 macOS 上运行（需要 hdiutil、lipo）。
# 用法: scripts/package.sh [版本号]
set -euo pipefail
cd "$(dirname "$0")/.."

VERSION="${1:-dev}"
OUT="$PWD/bin/release"
CACHE="$OUT/.cache"
CDN="https://cdn.one-world.ai/browsers"
WORK="$(mktemp -d)"
MOUNT="$WORK/dmg"
cleanup() {
  if [ -d "$MOUNT" ]; then hdiutil detach "$MOUNT" -quiet || true; fi
  rm -rf "$WORK"
}
trap cleanup EXIT
mkdir -p "$CACHE"

# 下载内置浏览器并校验 SHA256，已缓存的也重新校验。
fetch_browser() { # 版本 文件名
  local file="$CACHE/$1-$2" want got
  want="$( (curl -fsSL "$CDN/$1/$2.sha256" 2>/dev/null || curl -fsSL "$CDN/$1/SHA256SUMS") | awk -v f="$2" '$2 == f {print $1}')"
  [ -n "$want" ] || { echo "未找到 $2 的校验值" >&2; return 1; }
  if [ ! -f "$file" ]; then
    curl -fsSL --retry 3 -o "$file.part" "$CDN/$1/$2"
    mv "$file.part" "$file"
  fi
  got="$(shasum -a 256 "$file" | awk '{print $1}')"
  [ "$got" = "$want" ] || { echo "$2 校验失败，请删除 $file 后重试" >&2; return 1; }
}

build() { # GOOS GOARCH 输出
  CGO_ENABLED=0 GOOS="$1" GOARCH="$2" go build -trimpath -ldflags "-s -w -X main.version=$VERSION ${EXTRA_LDFLAGS:-}" -o "$3" .
}

build_web() {
  cd web
  [ -d node_modules ] || npm ci
  npx tsc -b
  npx vite build --outDir "$WORK/web" --logLevel warn
}

MAC_VERSION="$(tr -d '[:space:]' < browser/browser_version_macos.txt)"
WIN_VERSION="$(tr -d '[:space:]' < browser/browser_version_windows.txt)"

pids=()
(build_web) & pids+=($!)
build darwin arm64 "$WORK/mac-arm64" & pids+=($!)
build darwin amd64 "$WORK/mac-amd64" & pids+=($!)
build windows amd64 "$WORK/win.exe" & pids+=($!)
fetch_browser "$MAC_VERSION" macos-arm64.dmg & pids+=($!)
fetch_browser "$WIN_VERSION" windows-x64.zip & pids+=($!)
for pid in "${pids[@]}"; do wait "$pid"; done

# 只放入明确列出的文件，避免把本机的 cookies.json、feishu_config.json 打进包里。
MAC="$WORK/xhs-studio-macos"
WIN="$WORK/xhs-studio-windows-x64"
for dir in "$MAC" "$WIN"; do
  mkdir -p "$dir/web" "$dir/browser"
  cp -R "$WORK/web" "$dir/web/dist"
done

lipo -create "$WORK/mac-arm64" "$WORK/mac-amd64" -output "$MAC/xiaohongshu-mcp"
install -m 755 packaging/start.command "$MAC/start.command"
cp packaging/README.txt "$MAC/README.txt"
mkdir "$MOUNT"
hdiutil attach "$CACHE/$MAC_VERSION-macos-arm64.dmg" -nobrowse -readonly -mountpoint "$MOUNT" -quiet
cp -R "$MOUNT"/*.app "$MAC/browser/"

cp "$WORK/win.exe" "$WIN/xiaohongshu-mcp.exe"
# Windows 批处理需要 CRLF；说明文件加 BOM，旧版记事本才能正确识别中文。
sed 's/$/\r/' packaging/start.bat > "$WIN/start.bat"
{ printf '\xef\xbb\xbf'; sed 's/$/\r/' packaging/README.txt; } > "$WIN/README.txt"
unzip -q "$CACHE/$WIN_VERSION-windows-x64.zip" -d "$WIN/browser"
cp LICENSE "$MAC/LICENSE"
cp LICENSE "$WIN/LICENSE"

# 更新包不含浏览器和启动脚本，内容需与 update/install.go 的 updateItems 一致。
rm -f "$OUT"/xhs-studio-update-*.zip
(cd "$MAC" && zip -qr "$OUT/xhs-studio-update-macos.zip" xiaohongshu-mcp web/dist README.txt LICENSE)
(cd "$WIN" && zip -qr "$OUT/xhs-studio-update-windows-x64.zip" xiaohongshu-mcp.exe web/dist README.txt LICENSE)

rm -f "$OUT/xhs-studio-macos.zip" "$OUT/xhs-studio-windows-x64.zip"
ditto -c -k --norsrc --noextattr --keepParent "$MAC" "$OUT/xhs-studio-macos.zip" &
mac_zip=$!
(cd "$WORK" && zip -qr -1 "$OUT/xhs-studio-windows-x64.zip" "$(basename "$WIN")")
wait "$mac_zip"
(cd "$OUT" && shasum -a 256 xhs-studio-*.zip | tee SHA256SUMS)
