#!/usr/bin/env bash
# Microsoft's repository returned 403 during the PostgreSQL install in
# run 50688456798. Keep the runner's /etc/apt/sources.list and load only
# Ubuntu's extra sources and the Desktop job's PostgreSQL repository.
set -euo pipefail

sources="$RUNNER_TEMP/polyfin-apt"
mkdir -p "$sources"
for file in /etc/apt/sources.list.d/ubuntu.{list,sources} "$RUNNER_TEMP/pgdg.list"; do
	if [ -f "$file" ]; then ln -sf "$file" "$sources/"; fi
done
exec sudo apt-get -o Dir::Etc::sourceparts="$sources" -o Acquire::Retries=5 -o APT::Update::Error-Mode=any "$@"
