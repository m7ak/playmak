#!/bin/sh
# Builds dist/PLAYMAK.exe (Windows x64) from any OS. Usage: VERSION=1.0.0 ./build.sh
set -e
cd "$(dirname "$0")"
VERSION="${VERSION:-dev}"
mkdir -p dist
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath \
  -ldflags "-H windowsgui -s -w -X main.version=$VERSION" \
  -o dist/PLAYMAK.exe .
echo "built dist/PLAYMAK.exe (version $VERSION)"
