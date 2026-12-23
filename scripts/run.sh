#!/bin/sh
# Idempotent config setup for this machine. Does not install binaries or start anything.
set -eu

root=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
app="${HOME}/.config/superset"
index="${HOME}/.config/sessiond/data"

mkdir -p "$app/data" "$app/logs" "$index"

if [ ! -e "$app/settings.json" ]; then
    cp "$root/config/example/settings.example.json" "$app/settings.json"
fi
if [ ! -e "$app/.env" ]; then
    cp "$root/config/example/.env.example" "$app/.env"
fi

mkdir -p "$root/tmp"
ln -sfn "$app" "$root/tmp/config"
