#!/bin/bash
cd "$(dirname "$0")" || exit 1
PORT="${PORT:-18060}"
URL="http://localhost:$PORT"

ready() { curl -fs -o /dev/null --max-time 2 "http://127.0.0.1:$PORT/health"; }

if ready; then
  echo "服务已在运行，直接打开页面。"
  open "$URL"
  exit 0
fi

# 新版本启动失败时恢复旧版本，目录约定见 update/install.go。
# 全部恢复成功后才清除 pending，否则下次启动会继续恢复。
rollback() {
  echo "新版本未能启动，正在恢复旧版本。"
  if [ -f .update/backup/xiaohongshu-mcp ]; then
    mv -f .update/backup/xiaohongshu-mcp xiaohongshu-mcp || return 1
  fi
  if [ -d .update/backup/web/dist ]; then
    { rm -rf web/dist && mv .update/backup/web/dist web/dist; } || return 1
  fi
  touch .update/failed && rm -f .update/pending
}
restore_or_exit() {
  rollback && return
  read -r -p "恢复旧版本失败，请关闭窗口后重新打开本程序。"
  exit 1
}
if [ -f .update/pending ]; then restore_or_exit; fi

# 用户已允许本脚本运行，一并解除包内程序的下载隔离标记，避免逐个弹窗。
xattr -dr com.apple.quarantine . 2>/dev/null

(for _ in $(seq 60); do
  if ready; then open "$URL"; break; fi
  sleep 1
done) &

echo "正在启动，页面会自动打开。使用期间请保持本窗口开启，关闭窗口即停止服务。"
export XHS_SELF_UPDATE=1
while true; do
  ./xiaohongshu-mcp -port "127.0.0.1:$PORT"
  # 退出码 75 表示更新已安装，需要重新运行。
  if [ $? -eq 75 ]; then continue; fi
  if [ -f .update/pending ]; then restore_or_exit; continue; fi
  break
done
read -r -p "服务已停止，按回车键关闭。"
