#!/usr/bin/env bash
# Fetch the exact upload, both for the Mac's installation test and for
# signing on Linux. A retry of just one Mac can leave several artifacts
# with the same DMG filename in the run.
set -euo pipefail

arch=$1 id=$2 digest=${3#sha256:} out=$4
if [[ ! $arch =~ ^(arm64|x64)$ || ! $id =~ ^[1-9][0-9]*$ || ! $digest =~ ^[a-f0-9]{64}$ ]]; then
	echo "Missing or invalid Mac architecture, artifact ID or SHA-256" >&2
	exit 1
fi
image="Polyfin-Desktop-$VERSION-macos-$arch.dmg"
archive=$(mktemp "$RUNNER_TEMP/desktop-$arch.XXXXXX")
trap 'rm -f "$archive"' EXIT

# The upload can finish before the download endpoint sees it. Only
# retry the transfer. A wrong digest or a different file fails at once.
for delay in 0 2 5 10 20; do
	if [ "$delay" -gt 0 ]; then
		echo "Retrying artifact $id in ${delay}s"
		sleep "$delay"
	fi
	if gh api "repos/$GITHUB_REPOSITORY/actions/artifacts/$id/zip" > "$archive"; then
		echo "$digest  $archive" | shasum -a 256 -c -
		if [ "$(unzip -Z1 "$archive")" != "$image" ]; then
			echo "Expected only $image in artifact $id" >&2
			exit 1
		fi
		mkdir -p "$out"
		unzip -p "$archive" "$image" > "$out/$image"
		exit 0
	fi
done
echo "Could not download artifact $id for $image" >&2
exit 1
