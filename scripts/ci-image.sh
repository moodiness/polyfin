#!/usr/bin/env bash
# The read-only build and the tag's publishing job must see the same OCI
# index. Check it before either importing a platform or writing to GHCR.
set -euo pipefail

archive="oci-archive:$RUNNER_TEMP/image/polyfin.tar"
[[ $DIGEST =~ ^sha256:[a-f0-9]{64}$ ]]
index=$(mktemp)
trap 'rm -f "$index"' EXIT
skopeo inspect --raw "$archive" > "$index"
actual=$(sha256sum < "$index")
if [[ sha256:${actual%% *} != "$DIGEST" ]]; then
	echo "OCI index digest does not match the build" >&2
	exit 1
fi

# The native smoke test alone can pass with a missing arm64 build.
# Check the same bytes as the digest, leaving BuildKit's extra
# attestation manifests out of the platform count.
if ! jq -e '
	[.manifests[] | select(.platform.os == "linux"
		and (.platform.architecture == "amd64" or .platform.architecture == "arm64")
		and .annotations["vnd.docker.reference.type"] != "attestation-manifest")]
	| (map(.platform.architecture) | sort == ["amd64", "arm64"])
		and (map(.digest) | unique | length == 2)
		and all(.[].digest; test("^sha256:[a-f0-9]{64}$"))
' "$index" > /dev/null; then
	echo "Expected distinct linux/amd64 and linux/arm64 images in the OCI index" >&2
	exit 1
fi

# A platform entry can point to an image from a different build. Read
# each image's own configuration, including the one the runner cannot run.
for arch in amd64 arm64; do
	if ! skopeo --override-os linux --override-arch "$arch" inspect --config "$archive" |
		jq -e --arg arch "$arch" --arg version "$VERSION" --arg revision "$GITHUB_SHA" '
			.os == "linux" and .architecture == $arch
			and .config.Labels["org.opencontainers.image.version"] == $version
			and .config.Labels["org.opencontainers.image.revision"] == $revision
		' > /dev/null; then
		echo "Expected linux/$arch image for $VERSION at $GITHUB_SHA" >&2
		exit 1
	fi
done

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
