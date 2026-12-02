#!/bin/bash
# Выпуск: ./release.sh "что нового" — сборка под все системы, GitHub-релиз, копия на сервер ClawdApp (запасной источник).
set -euo pipefail
cd "$(dirname "$0")"
v=$(grep -oP '^var version = "\K[^"]+' main.go)
notes="${1:-}"
rm -rf dist/rel; mkdir -p dist/rel
for t in windows/amd64 windows/arm64 linux/amd64 linux/arm64 darwin/amd64 darwin/arm64; do
	os=${t%/*}; arch=${t#*/}; n="clawd-$os-$arch"; [ "$os" = windows ] && n="$n.exe"
	GOOS=$os GOARCH=$arch CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "dist/rel/$n" .
done
python3 - "$v" "$notes" <<'PY'
import hashlib, json, os, sys
d = "dist/rel"
sha = {f: hashlib.sha256(open(os.path.join(d, f), "rb").read()).hexdigest() for f in sorted(os.listdir(d)) if f.startswith("clawd-")}
json.dump({"version": sys.argv[1], "notes": sys.argv[2], "sha256": sha}, open(os.path.join(d, "clawd-cli.json"), "w"), ensure_ascii=False, indent=1)
PY
gh release create "v$v" dist/rel/* --repo notChai69/clawd-cli --title "clawd $v" --notes "${notes:-clawd $v}"
U=~/hub/pub/updates   # старые клиенты (≤1.0.7) обновляются отсюда
cp dist/rel/clawd-windows-amd64.exe "$U/clawd-$v.exe"; cp dist/rel/clawd-linux-amd64 "$U/clawd-$v-linux"
cp dist/rel/clawd-cli.json "$U/clawd-cli.json"
echo "✓ v$v выпущен"
