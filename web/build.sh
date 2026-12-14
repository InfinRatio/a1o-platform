#!/bin/sh
set -eu

pwd

while IFS= read -r theme; do
    echo "Building theme: $theme"
    cd "$theme"
    npm ci --legacy-peer-deps
    npm run build
    cd ..
done < THEMES
