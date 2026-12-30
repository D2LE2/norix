#!/usr/bin/env bash
# Builds the files that the Terraform Registry reads, in dist/. It does not sign or publish them.
#   ./release.sh 1.0.0
set -euo pipefail
version="${1:-}"
version="${version#v}"
if [[ ! "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ || "$version" == 0.0.0* ]]; then
  echo "usage: $0 <version>, for example 1.0.0" >&2
  exit 1
fi
cd "$(dirname "${BASH_SOURCE[0]}")"
mkdir dist || { echo "dist/ has the files of another build: move it first" >&2; exit 1; }
name="terraform-provider-norix_$version"
for platform in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
  os="${platform%/*}" arch="${platform#*/}"
  binary="dist/bin/${os}_${arch}/terraform-provider-norix_v$version"
  if [[ "$os" == windows ]]; then binary="$binary.exe"; fi
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath \
    -ldflags "-s -w -X main.version=$version" -o "$binary" .
  zip -qjX "dist/${name}_${os}_${arch}.zip" "$binary"
done
cp terraform-registry-manifest.json "dist/${name}_manifest.json"
(cd dist && sha256sum "$name"* > "${name}_SHA256SUMS")
ls -l dist
