#!/usr/bin/env bash
# The read-only build and the tag's publishing job must see the same OCI
# index. Check it before either importing a platform or writing to GHCR.
set -euo pipefail

archive="oci-archive:$RUNNER_TEMP/image/polyfin.tar"
[[ $DIGEST =~ ^sha256:[a-f0-9]{64}$ ]]
skopeo inspect --raw "$archive" | sha256sum --check <(echo "${DIGEST#sha256:}  -")

case "$1" in
load)
	# Docker's classic image store needs a single-platform image. The
	# original archive stays intact, including provenance and SBOMs.
	skopeo copy "$archive" docker-daemon:polyfin-local:check
	;;
publish)
	# Copy all platforms and attestations once. Move the public tags
	# only after the registry has accepted the expected digest.
	repo="docker://$IMAGE"
	copy() {
		skopeo copy --all --preserve-digests --retry-times 3 --digestfile "$RUNNER_TEMP/digest" "$1" "$repo:$2"
		test "$(cat "$RUNNER_TEMP/digest")" = "$DIGEST"
	}
	copy "$archive" "sha-$GITHUB_SHA"
	copy "$repo@$DIGEST" "$VERSION"
	if [ "$PRERELEASE" = false ]; then copy "$repo@$DIGEST" latest; fi
	;;
*) exit 2 ;;
esac
