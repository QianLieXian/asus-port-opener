#!/bin/sh
set -eu
cd "$(dirname "$0")"
cp ../router.sh router.sh
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 "${GO:-go}" build -trimpath -buildvcs=false -ldflags="-H windowsgui -s -w" -o ASUS-Port-Opener.exe .
