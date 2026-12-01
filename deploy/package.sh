#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
arch=${1:-amd64}
case "$arch" in
  amd64|arm64) ;;
  *) echo '使用 sh deploy/package.sh amd64 或 arm64' >&2; exit 1 ;;
esac
npm run build
mkdir -p release
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags='-s -w' -o "$stage/easytrade" .
cp -R dist deploy/easytrade.service deploy/install.sh "$stage/"
COPYFILE_DISABLE=1 tar -czf "$stage/package.tgz" -C "$stage" easytrade dist easytrade.service install.sh
mv "$stage/package.tgz" "release/easytrade-linux-$arch.tar.gz"
