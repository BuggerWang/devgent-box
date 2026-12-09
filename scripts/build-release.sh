#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT_DIR="${ROOT_DIR}/dist"
mkdir -p "${OUT_DIR}"

echo "==> Building embedded Web UI..."
(cd "${ROOT_DIR}/web" && pnpm build)

echo "==> Running Go unit tests..."
(cd "${ROOT_DIR}" && CGO_ENABLED=0 go test -count=1 ./...)

TARGETS=(
  "linux amd64 devgent-box-linux-amd64"
  "darwin arm64 devgent-box-darwin-arm64"
  "darwin amd64 devgent-box-darwin-amd64"
  "windows amd64 devgent-box-windows-amd64.exe"
)

rm -f "${OUT_DIR}"/loreline-hub-*

for entry in "${TARGETS[@]}"; do
  read -r os arch name <<< "${entry}"
  echo "==> Compiling ${name} (${os}/${arch})..."
  ldflags="-s -w"
  if [[ "${os}" == "windows" ]]; then
    ldflags="-H=windowsgui -s -w"
  fi
  (cd "${ROOT_DIR}" && CGO_ENABLED=0 GOOS="${os}" GOARCH="${arch}" go build -ldflags="${ldflags}" -o "${OUT_DIR}/${name}" ./cmd/devgent-box)
done

# Also atomically refresh local bin/devgent-box (works even while an old instance is running on Linux)
mkdir -p "${ROOT_DIR}/bin"
cp "${OUT_DIR}/devgent-box-linux-amd64" "${ROOT_DIR}/bin/devgent-box.tmp"
mv -f "${ROOT_DIR}/bin/devgent-box.tmp" "${ROOT_DIR}/bin/devgent-box"

echo ""
echo "Release binaries ready in ${OUT_DIR}:"
ls -lh "${OUT_DIR}"
