#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PLUGIN_ID="${1:?usage: build-single.sh <plugin-id> <version>}"
VERSION="${2:?usage: build-single.sh <plugin-id> <version>}"
STAGE_DIR="${ROOT_DIR}/dist/stage"
OUT_DIR="${ROOT_DIR}/dist/release"

rm -rf "${STAGE_DIR}" "${OUT_DIR}"
mkdir -p "${STAGE_DIR}" "${OUT_DIR}"

if [[ -d "${ROOT_DIR}/skins/${PLUGIN_ID}" ]]; then
  dir="${STAGE_DIR}/${PLUGIN_ID}"
  mkdir -p "${dir}"
  cp -r "${ROOT_DIR}/skins/${PLUGIN_ID}/." "${dir}/"
  if [[ -f "${dir}/manifest.json" ]]; then
    sed -i "s/\"version\": \"[^\"]*\"/\"version\": \"${VERSION}\"/" "${dir}/manifest.json"
  fi
  (
    cd "${dir}"
    zip -9 -q "${OUT_DIR}/bitaria-skin-${PLUGIN_ID}-${VERSION}.zip" ./*
  )
elif [[ -d "${ROOT_DIR}/features/${PLUGIN_ID}" ]]; then
  dir="${STAGE_DIR}/${PLUGIN_ID}"
  mkdir -p "${dir}"
  cp -r "${ROOT_DIR}/features/${PLUGIN_ID}/." "${dir}/"
  if [[ -f "${dir}/manifest.json" ]]; then
    sed -i "s/\"version\": \"[^\"]*\"/\"version\": \"${VERSION}\"/" "${dir}/manifest.json"
  fi
  (
    cd "${dir}"
    zip -9 -q "${OUT_DIR}/bitaria-feature-${PLUGIN_ID}-${VERSION}.zip" ./*
  )
elif [[ "${PLUGIN_ID}" == "official.provider-netease" ]]; then
  build_netease_target() {
    local plat="$1" goos="$2" goarch="$3" bin_name="$4"
    local dir="${STAGE_DIR}/netease-${plat}"
    mkdir -p "${dir}/assets" "${dir}/ui"
    (
      cd "${ROOT_DIR}/providers/netease"
      GOOS="${goos}" GOARCH="${goarch}" CGO_ENABLED=0 \
        go build -trimpath -ldflags="-s -w" \
        -o "${dir}/${bin_name}" \
        ./cmd/bitaria-ncm-bridge
    )
    cp -f "${ROOT_DIR}/covers/official.provider-netease.webp" "${dir}/assets/cover.webp"
    cp -f "${ROOT_DIR}/providers/netease/ui/listen-together.js" "${dir}/ui/listen-together.js"
    cat > "${dir}/manifest.json" <<EOF
{
  "id": "official.provider-netease",
  "provider_id": "netease",
  "name": "BitAria NetEase Provider Bridge",
  "display_name": "网易云音乐",
  "version": "${VERSION}",
  "platform": "${plat}",
  "entry": "${bin_name}",
  "ui_entries": {
    "listenTogether": "ui/listen-together.js"
  },
  "repo": "https://github.com/TnoxouL/bitaria-official-plugins",
  "cover": "assets/cover.webp",
  "accent_color": "#e11d48",
  "scan_hint": "请使用网易云音乐 App 扫描二维码"
}
EOF
    (
      cd "${dir}"
      zip -9 -q -r "${OUT_DIR}/bitaria-provider-netease-${VERSION}-${plat}.zip" \
        manifest.json "${bin_name}" assets/cover.webp ui/listen-together.js
    )
  }
  (cd "${ROOT_DIR}/providers/netease" && go test -count=1 ./...)
  build_netease_target "windows-x64" "windows" "amd64" "bitaria-ncm-bridge.exe"
  build_netease_target "linux-x64" "linux" "amd64" "bitaria-ncm-bridge"
  build_netease_target "macos-arm64" "darwin" "arm64" "bitaria-ncm-bridge"
  build_netease_target "macos-x86_64" "darwin" "amd64" "bitaria-ncm-bridge"
elif [[ "${PLUGIN_ID}" == "official.provider-qqmusic" ]]; then
  dir="${STAGE_DIR}/qqmusic"
  mkdir -p "${dir}/assets"
  cp -f "${ROOT_DIR}/providers/qqmusic/qqmusic-provider.js" "${dir}/qqmusic-provider.js"
  cp -f "${ROOT_DIR}/covers/official.provider-qqmusic.webp" "${dir}/assets/cover.webp"
  sed "s/\"version\": \"[^\"]*\"/\"version\": \"${VERSION}\"/" \
    "${ROOT_DIR}/providers/qqmusic/manifest.json" > "${dir}/manifest.json"
  (
    cd "${dir}"
    zip -9 -q -r "${OUT_DIR}/bitaria-provider-qqmusic-${VERSION}.zip" \
      manifest.json qqmusic-provider.js assets/cover.webp
  )
else
  echo "Unsupported single plugin id: ${PLUGIN_ID}" >&2
  exit 1
fi

(
  cd "${OUT_DIR}"
  sha256sum *.zip > SHA256SUMS.txt
)

ls -lh "${OUT_DIR}"
