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
elif [[ "${PLUGIN_ID}" == "official.provider-qqmusic" ]]; then
  dir="${STAGE_DIR}/qqmusic"
  mkdir -p "${dir}"
  cp -f "${ROOT_DIR}/providers/qqmusic/qqmusic-provider.js" "${dir}/qqmusic-provider.js"
  sed "s/\"version\": \"[^\"]*\"/\"version\": \"${VERSION}\"/" \
    "${ROOT_DIR}/providers/qqmusic/manifest.json" > "${dir}/manifest.json"
  (
    cd "${dir}"
    zip -9 -q "${OUT_DIR}/bitaria-provider-qqmusic-${VERSION}.zip" manifest.json qqmusic-provider.js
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
