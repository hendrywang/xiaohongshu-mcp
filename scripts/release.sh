#!/bin/bash
# 发布新版本到 GitCode，已安装的用户会收到更新提示。只能在 macOS 上运行。
# 用法: scripts/release.sh vX.Y.Z "更新说明"
# 需要 .secret/gitcode_token 中的 GitCode 访问令牌；公开发布前会弹窗确认。
set -euo pipefail
cd "$(dirname "$0")/.."

VERSION="${1:?用法: scripts/release.sh vX.Y.Z 更新说明}"
NOTES="${2:?请填写更新说明，用户会在更新提示中看到}"
[[ "$VERSION" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "版本号应为 vX.Y.Z" >&2; exit 1; }

GITCODE_TOKEN="$(cat .secret/gitcode_token)" || { echo "请先把 GitCode 令牌保存到 .secret/gitcode_token" >&2; exit 1; }

go test ./...
scripts/package.sh "$VERSION"
go run ./cmd/release -version "$VERSION" -notes "$NOTES" sign

osascript - "$VERSION" "$NOTES" >/dev/null <<'EOF' || { echo "已取消，未发布。"; exit 1; }
on run argv
  display dialog "即将公开发布 " & item 1 of argv & "，所有用户都会收到更新提示。" & return & return & item 2 of argv with title "发布 XHS Studio" buttons {"取消", "发布"} default button "发布" cancel button "取消"
end run
EOF
GITCODE_TOKEN="$GITCODE_TOKEN" go run ./cmd/release -version "$VERSION" -notes "$NOTES" publish
