#!/usr/bin/env bash
# A native import alone cannot detect an archive missing the other platform.
set -euo pipefail

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export RUNNER_TEMP="$work" IMAGE=example.invalid/polyfin VERSION=dev GITHUB_SHA=test PRERELEASE=false
cat > "$work/skopeo" <<'STUB'
#!/usr/bin/env bash
set -eu
case "$1" in
inspect)
	test "$2" = --raw
	test "$3" = "oci-archive:$RUNNER_TEMP/image/polyfin.tar"
	cat "$RUNNER_TEMP/index"
	;;
copy)
	echo "$*" >> "$RUNNER_TEMP/copies"
	if [[ $2 == --all ]]; then
		echo "$DIGEST" > "$RUNNER_TEMP/digest"
	else
		test "$2" = "oci-archive:$RUNNER_TEMP/image/polyfin.tar"
		test "$3" = docker-daemon:polyfin-local:check
	fi
	;;
*) exit 2 ;;
esac
STUB
chmod +x "$work/skopeo"
export PATH="$work:$PATH"

amd64='{"platform":{"os":"linux","architecture":"amd64"},"digest":"sha256:'"$(printf '%064d' 1)"'"}'
arm64='{"platform":{"os":"linux","architecture":"arm64","variant":"v8"},"digest":"sha256:'"$(printf '%064d' 2)"'"}'
attestation='{"platform":{"os":"unknown","architecture":"unknown"},"annotations":{"vnd.docker.reference.type":"attestation-manifest"}}'

check() {
	local want=$1 manifests=$2 digest mode got copies
	printf '{"schemaVersion":2,"manifests":[%s]}\n' "$manifests" > "$work/index"
	digest=$(sha256sum < "$work/index" | cut -d' ' -f1)
	for mode in load publish; do
		: > "$work/copies"
		got=reject
		if DIGEST="sha256:${3:-$digest}" scripts/ci-image.sh "$mode" > "$work/log" 2>&1; then got=accept; fi
		copies=0
		if [[ $want == accept ]]; then
			if [[ $mode == load ]]; then copies=1; else copies=3; fi
		fi
		if [[ $got != "$want" ]] || [[ $(wc -l < "$work/copies") -ne $copies ]]; then
			cat "$work/log" >&2
			echo "Expected $mode to $want $manifests with $copies copies" >&2
			exit 1
		fi
	done
}

check accept "$amd64,$arm64"
check accept "$arm64,$attestation,$amd64,$attestation"
check reject "$amd64,$attestation"
check reject "$arm64"
check reject "$amd64,$arm64,$arm64"
check reject "$amd64,${arm64/linux/windows}"
check reject "$amd64,${amd64/amd64/arm64}"
check reject "$amd64,${arm64/sha256:/invalid:}"
check reject "$amd64,$arm64" "$(printf '%064d' 0)"
