#!/usr/bin/env bash
# Use the same two-parent shape and shallow history as a pull request.
set -euo pipefail
script="$(cd "$(dirname "$0")" && pwd)/ci-pr-scope.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cd "$work"
git init -q repo
cd repo
git config user.name test
git config user.email test@example.com
echo base > Dockerfile
git add .
git commit -qm base
base=$(git rev-parse HEAD)

check() {
	local want=$1 got
	shift
	got=$(bash "$script" "$@")
	if [[ $got != "scope=$want" ]]; then
		echo "Expected $want, got $got" >&2
		exit 1
	fi
}

merge() {
	local tree
	git add -A
	tree=$(git write-tree)
	head=$(git commit-tree "$tree" -p "$base" -m head)
	git update-ref HEAD "$(git commit-tree "$tree" -p "$base" -p "$head" -m merge)"
}

merge
check full "$base" "$head"
mkdir -p docs/scripts/bench internal/library .github/release-notes
touch README.md docs/catalog.md
merge
check docs "$base" "$head"
touch internal/library/catalog.go .github/release-notes/1.2.3.md
merge
check server "$base" "$head"
mkdir -p internal/{playlistimport,rtsp,source,testfs/mediatool} web/src/i18n/{fr,pt-BR}
touch internal/playlistimport/actions.go internal/rtsp/conn.go internal/source/fetch.go \
	internal/testfs/mediatool/mediatool_test.go web/src/i18n/fr/settings.ts web/src/i18n/pt-BR/settings.ts
merge
check server "$base" "$head"
check full "$head" "$base"
git clone -q --depth=2 --no-checkout "file://$work/repo" "$work/shallow"
(
	cd "$work/shallow"
	git sparse-checkout set --no-cone /README.md
	git checkout -q
	check server "$base" "$head"
)

for path in docs/scripts/bench/run.mjs docs/scripts/bench/set.json go.sum web/src/api.ts \
	web/src/i18n/index.tsx web/src/i18n/fr/nested/app.ts web/package-lock.json internal/source/io_arm64.go \
	.github/workflows/ci.yml scripts/packaging/linux.sh internal/desktop/app.go internal/library/disk_windows.go \
	internal/cluster/start.go cmd/polyfin/main.go unknown $'odd\npath'; do
	mkdir -p "$(dirname "$path")"
	touch "$path"
	merge
	check full "$base" "$head"
	rm "$path"
done
mv Dockerfile docs/moved.md
merge
check full "$base" "$head"
