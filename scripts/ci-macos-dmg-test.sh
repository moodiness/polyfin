#!/usr/bin/env bash
# Exercise the Mac download on pull requests, without a Mac or a token.
set -euo pipefail

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export RUNNER_TEMP="$work" GITHUB_REPOSITORY=example/polyfin VERSION=dev
image=Polyfin-Desktop-dev-macos-arm64.dmg
printf 'tested image' > "$work/$image"
zip -qj "$work/upload.zip" "$work/$image"
digest=$(shasum -a 256 "$work/upload.zip" | cut -d' ' -f1)

# A failed transfer writes a partial response. Every retry must use
# the exact ID returned by the upload.
cat > "$work/gh" <<'STUB'
#!/usr/bin/env bash
set -eu
echo "$*" >> "$RUNNER_TEMP/requests"
test "$*" = "api repos/example/polyfin/actions/artifacts/42/zip"
if [ "$(wc -l < "$RUNNER_TEMP/requests")" -le "$MISSES" ]; then
	echo partial
	exit 1
fi
cat "$RUNNER_TEMP/upload.zip"
STUB
printf '#!/bin/sh\nexit 0\n' > "$work/sleep"
chmod +x "$work/gh" "$work/sleep"
export PATH="$work:$PATH"

fetch() {
	: > "$work/requests"
	MISSES=${MISSES:-0} scripts/ci-macos-dmg.sh "$@" "$work/out"
}
MISSES=1 fetch arm64 42 "sha256:$digest"
cmp "$work/$image" "$work/out/$image"
test "$(wc -l < "$work/requests")" -eq 2
rm "$work/out/$image"

reject() {
	local expected_requests=$1
	shift
	if fetch "$@" > "$work/log" 2>&1 ||
		[ "$(wc -l < "$work/requests")" -ne "$expected_requests" ] ||
		[ -n "$(ls -A "$work/out")" ]; then
		cat "$work/log" >&2
		exit 1
	fi
}
MISSES=9 reject 5 arm64 42 "$digest"
reject 1 arm64 42 "$(printf '%064d' 0)"
reject 1 x64 42 "$digest"
reject 0 arm64 '' "$digest"
reject 0 arm64 42 ''

printf 'extra file' > "$work/unexpected"
zip -qj "$work/upload.zip" "$work/unexpected"
reject 1 arm64 42 "$(shasum -a 256 "$work/upload.zip" | cut -d' ' -f1)"
