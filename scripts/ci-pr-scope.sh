#!/usr/bin/env bash
# Only a recognized merge can opt out of jobs. The workflow defaults to
# a full PR run on checkout failure, a missing parent or an unreadable diff.
set -euo pipefail

parents=$(git rev-list --parents -n 1 HEAD)
if [[ ${parents#* } != "$1 $2" ]]; then
	echo scope=full
	exit 0
fi

files=$(mktemp)
trap 'rm -f "$files"' EXIT
# A move out of a sensitive path must still count as a deletion there.
git diff --name-only --no-renames -z "$1" HEAD -- > "$files"
scope=docs
if [[ ! -s $files ]]; then scope=full; fi
while IFS= read -r -d '' path; do
	case $path in
		docs/scripts/bench/*.mjs|docs/scripts/bench/*.json) scope=full; break ;;
		docs/*|.github/ISSUE_TEMPLATE/*|.github/DISCUSSION_TEMPLATE/*|.github/pull_request_template.md|.github/workflows/pages.yml) continue ;;
		.github/release-notes/*.md) scope=server; continue ;;
		*_windows*.go|*_linux*.go|*_darwin*.go|*_amd64*.go|*_arm64*.go) scope=full; break ;;
	esac
	if [[ $path =~ ^[^/]+\.md$ ]]; then continue; fi
	# The native Desktop jobs still build and start the server. Keep
	# packaging for boot, platform, dependency, build and unknown paths.
	if [[ $path =~ ^internal/(accounts|addons|admin|homerows|iptv|jellyfin|library|metrics|playback|playlistimport|playlists|plays|rtsp|source|stremio|testfs/mediatool|watchlist)/[^/]+\.go$ ||
		$path =~ ^web/src/i18n/[a-z]{2}(-[A-Z]{2})?/[a-zA-Z0-9_-]+\.ts$ ]]; then
		scope=server
		continue
	fi
	scope=full
	break
done < "$files"
echo "scope=$scope"
