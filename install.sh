#!/bin/sh
# Установка clawd на Linux / macOS:  curl -fsSL https://raw.githubusercontent.com/notChai69/clawd-cli/main/install.sh | sh
set -e
repo=notChai69/clawd-cli
case "$(uname -s)" in
	Linux) os=linux ;;
	Darwin) os=darwin ;;
	*) echo "Эта система не поддерживается: $(uname -s)"; exit 1 ;;
esac
case "$(uname -m)" in
	x86_64|amd64) arch=amd64 ;;
	arm64|aarch64) arch=arm64 ;;
	*) echo "Этот процессор не поддерживается: $(uname -m)"; exit 1 ;;
esac
dir="${CLAWD_INSTALL_DIR:-$HOME/.local/bin}"
mkdir -p "$dir"
echo ""
echo "  Ставлю clawd ($os-$arch)…"
curl -fsSL "https://github.com/$repo/releases/latest/download/clawd-$os-$arch" -o "$dir/clawd.new"
chmod +x "$dir/clawd.new"
mv -f "$dir/clawd.new" "$dir/clawd"
echo "  ✓ $("$dir/clawd" version) установлен в $dir"
case ":$PATH:" in
	*":$dir:"*) ;;
	*) echo ""; echo "  Добавь в PATH (в ~/.bashrc или ~/.zshrc):"; echo "    export PATH=\"$dir:\$PATH\"" ;;
esac
echo ""
echo "  Дальше:  clawd login   — вход через Telegram"
echo "           clawd         — чат"
echo ""
