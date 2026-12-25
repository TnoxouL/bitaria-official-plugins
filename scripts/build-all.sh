#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${1:-0.6.1}"
STAGE_DIR="${ROOT_DIR}/dist/stage"
OUT_DIR="${ROOT_DIR}/dist/release"

rm -rf "${STAGE_DIR}" "${OUT_DIR}"
mkdir -p "${STAGE_DIR}" "${OUT_DIR}"

build_netease_target() {
  local plat="$1" goos="$2" goarch="$3" bin_name="$4"
  local dir="${STAGE_DIR}/netease-${plat}"
  mkdir -p "${dir}"
  (
    cd "${ROOT_DIR}/providers/netease"
    GOOS="${goos}" GOARCH="${goarch}" CGO_ENABLED=0 \
      go build -trimpath -ldflags="-s -w" \
      -o "${dir}/${bin_name}" \
      ./cmd/bitaria-ncm-bridge
  )
  cat > "${dir}/manifest.json" <<EOF
{
  "id": "official.provider-netease",
  "provider_id": "netease",
  "name": "BitAria NetEase Provider Bridge",
  "display_name": "网易云音乐",
  "version": "${VERSION}",
  "platform": "${plat}",
  "entry": "${bin_name}",
  "accent_color": "#e11d48",
  "scan_hint": "请使用网易云音乐 App 扫描二维码"
}
EOF
  (
    cd "${dir}"
    zip -9 -q "${OUT_DIR}/bitaria-provider-netease-${VERSION}-${plat}.zip" manifest.json "${bin_name}"
  )
}

build_netease_target "windows-x64" "windows" "amd64" "bitaria-ncm-bridge.exe"
build_netease_target "linux-x64" "linux" "amd64" "bitaria-ncm-bridge"
build_netease_target "macos-arm64" "darwin" "arm64" "bitaria-ncm-bridge"
build_netease_target "macos-x86_64" "darwin" "amd64" "bitaria-ncm-bridge"

QQ_STAGE="${STAGE_DIR}/qqmusic"
mkdir -p "${QQ_STAGE}"
cp -f "${ROOT_DIR}/providers/qqmusic/qqmusic-provider.js" "${QQ_STAGE}/qqmusic-provider.js"
sed "s/\"version\": \"[^\"]*\"/\"version\": \"${VERSION}\"/" \
  "${ROOT_DIR}/providers/qqmusic/manifest.json" > "${QQ_STAGE}/manifest.json"
(
  cd "${QQ_STAGE}"
  zip -9 -q "${OUT_DIR}/bitaria-provider-qqmusic-${VERSION}.zip" manifest.json qqmusic-provider.js
)

for dir in "${ROOT_DIR}/skins"/*/; do
  [[ -d "${dir}" ]] || continue
  skin_id="$(basename "${dir}")"
  (
    cd "${dir}"
    zip -9 -q "${OUT_DIR}/bitaria-skin-${skin_id}-${VERSION}.zip" ./*
  )
done

for dir in "${ROOT_DIR}/features"/*/; do
  [[ -d "${dir}" ]] || continue
  feat_id="$(basename "${dir}")"
  (
    cd "${dir}"
    zip -9 -q "${OUT_DIR}/bitaria-feature-${feat_id}-${VERSION}.zip" ./*
  )
done

(
  cd "${OUT_DIR}"
  sha256sum *.zip > SHA256SUMS.txt
)

ls -lh "${OUT_DIR}"
