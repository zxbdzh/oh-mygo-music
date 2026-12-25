#!/usr/bin/env bash
# 把 mygo 的 screencast 补丁应用到模块缓存的一份副本，并生成 go.work。
# 必须在 go build / go test / go tool mygo 之前运行；CI 和本地开发相同。
set -euo pipefail
cd "$(dirname "$0")/../.."

# 已有工作区时 go list 会显示 replace 后的本地版本，先移除再读 go.mod 的版本。
rm -f go.work go.work.sum

version=$(go list -m -f '{{.Version}}' github.com/egoist/mygo)
moddir="$(go env GOMODCACHE)/github.com/egoist/mygo@$version"
if [ ! -d "$moddir" ]; then
	go mod download "github.com/egoist/mygo@$version"
fi

dest=".cache/mygo-$version"
rm -rf "$dest"
mkdir -p .cache
cp -r "$moddir" "$dest"
chmod -R u+w "$dest"
# git apply 比 patch 更常见；它不需要目标目录是 Git 仓库。
# Windows 检出会把补丁转成 CRLF，而模块源码是 LF：先归一化，否则 hunk 全部对不上。
for name in screencast ui-row-height glass-force menu-material reduce-motion updater-launch updater-window; do
	patchfile="$(pwd)/tools/mygo-screencast/$name.patch"
	lfpatch="$(pwd)/$dest/$name.lf.patch"
	tr -d '\r' < "$patchfile" > "$lfpatch"
	(cd "$dest" && git apply -p1 "$lfpatch")
	rm -f "$lfpatch"
done

cat > go.work <<EOF
go 1.27.3

use (
	.
	./$dest
)
EOF

echo "mygo $version patched at $dest"
