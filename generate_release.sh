#!/bin/sh
set -eu

cd "$(dirname "$0")"

bazel build //:windows-release //:windows-release-zip //:linux-release

VERSION=$(tr -d '[:space:]' < ./VERSION)
mkdir -p release

install -m 644 bazel-bin/wordlawn-setup.exe "release/wordlawn-${VERSION}-setup.exe"
install -m 644 bazel-bin/windows-release.zip "release/windows-${VERSION}.zip"
install -m 644 bazel-bin/linux-release.tar.gz "release/linux-${VERSION}.tar.gz"
