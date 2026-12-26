#!/usr/bin/env bash
set -euo pipefail

MAX_BYTES=31457280

ARCH=""
BINARY=""
VERSION=""
OUT_DIR=""
ICON=""
PLIST_TEMPLATE=""
RAW_DYLIB=""
NOTICES=""
LICENSE_FILE=""
STAGE_DIR=""

usage() {
  cat <<'EOF' >&2
Usage: package-macos.sh --arch <amd64|arm64> --binary <path> --version <ver>
                        --out-dir <dir> --icon <icon.png> --plist-template <Info.plist.tmpl>
                        [--raw-dylib <libaicsiy_raw.dylib>] [--notices <THIRD-PARTY-NOTICES.txt>]
                        [--license <LICENSE>] [--stage-dir <dir>]
EOF
  exit 2
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --arch) ARCH="${2:-}"; shift 2 ;;
    --binary) BINARY="${2:-}"; shift 2 ;;
    --version) VERSION="${2:-}"; shift 2 ;;
    --out-dir) OUT_DIR="${2:-}"; shift 2 ;;
    --icon) ICON="${2:-}"; shift 2 ;;
    --plist-template) PLIST_TEMPLATE="${2:-}"; shift 2 ;;
    --raw-dylib) RAW_DYLIB="${2:-}"; shift 2 ;;
    --notices) NOTICES="${2:-}"; shift 2 ;;
    --license) LICENSE_FILE="${2:-}"; shift 2 ;;
    --stage-dir) STAGE_DIR="${2:-}"; shift 2 ;;
    -h|--help) usage ;;
    *) echo "Unknown argument: $1" >&2; usage ;;
  esac
done

[[ -n "$ARCH" && -n "$BINARY" && -n "$VERSION" && -n "$OUT_DIR" && -n "$ICON" && -n "$PLIST_TEMPLATE" ]] || usage
if [[ ! "$ARCH" =~ ^(amd64|arm64)$ ]]; then
  echo "Invalid arch (expected amd64 or arm64): $ARCH" >&2
  exit 1
fi
if [[ ! "$VERSION" =~ ^[0-9A-Za-z._+-]+$ ]]; then
  echo "Invalid version string: $VERSION" >&2
  exit 1
fi
for f in "$BINARY" "$ICON" "$PLIST_TEMPLATE"; do
  [[ -f "$f" ]] || { echo "Missing required file: $f" >&2; exit 1; }
done

mkdir -p "$OUT_DIR"
if [[ -z "$STAGE_DIR" ]]; then
  STAGE_DIR="${OUT_DIR}/staging-darwin-${ARCH}"
fi
rm -rf "$STAGE_DIR"

APP_DIR="${STAGE_DIR}/aicsiy.app"
mkdir -p "${APP_DIR}/Contents/MacOS" "${APP_DIR}/Contents/Resources" "${APP_DIR}/Contents/Frameworks"

cp "$BINARY" "${APP_DIR}/Contents/MacOS/aicsiy"
chmod 755 "${APP_DIR}/Contents/MacOS/aicsiy"

if [[ -n "$RAW_DYLIB" && -f "$RAW_DYLIB" ]]; then
  cp "$RAW_DYLIB" "${APP_DIR}/Contents/Frameworks/libaicsiy_raw.dylib"
  chmod 755 "${APP_DIR}/Contents/Frameworks/libaicsiy_raw.dylib"
  codesign --force --sign - "${APP_DIR}/Contents/Frameworks/libaicsiy_raw.dylib"
fi

ICONSET="${STAGE_DIR}/aicsiy.iconset"
mkdir -p "$ICONSET"
for sz in 16 32 128 256; do
  sips -z "$sz" "$sz" "$ICON" --out "${ICONSET}/icon_${sz}x${sz}.png" >/dev/null
done
sips -z 32 32 "$ICON" --out "${ICONSET}/icon_16x16@2x.png" >/dev/null
sips -z 64 64 "$ICON" --out "${ICONSET}/icon_32x32@2x.png" >/dev/null
sips -z 256 256 "$ICON" --out "${ICONSET}/icon_128x128@2x.png" >/dev/null
iconutil -c icns "$ICONSET" -o "${APP_DIR}/Contents/Resources/aicsiy.icns"
rm -rf "$ICONSET"

sed "s/__VERSION__/${VERSION}/g" "$PLIST_TEMPLATE" > "${APP_DIR}/Contents/Info.plist"
plutil -lint "${APP_DIR}/Contents/Info.plist"

codesign --force --deep --sign - "$APP_DIR"
codesign --verify --deep --strict "$APP_DIR"

ln -s /Applications "${STAGE_DIR}/Applications"

TAR_ITEMS=("aicsiy.app")
if [[ -n "$LICENSE_FILE" && -f "$LICENSE_FILE" ]]; then
  cp "$LICENSE_FILE" "${STAGE_DIR}/LICENSE"
  TAR_ITEMS+=("LICENSE")
fi
if [[ -n "$NOTICES" && -f "$NOTICES" ]]; then
  cp "$NOTICES" "${STAGE_DIR}/THIRD-PARTY-NOTICES.txt"
  TAR_ITEMS+=("THIRD-PARTY-NOTICES.txt")
fi

DMG_PATH="${OUT_DIR}/aicsiy-v${VERSION}-darwin-${ARCH}.dmg"
TAR_PATH="${OUT_DIR}/aicsiy-darwin-${ARCH}.tar.gz"
rm -f "$DMG_PATH" "$TAR_PATH"

hdiutil create -volname "aicsiy ${VERSION}" -srcfolder "$STAGE_DIR" -ov -format UDZO "$DMG_PATH" >/dev/null
tar -czf "$TAR_PATH" -C "$STAGE_DIR" "${TAR_ITEMS[@]}"

for art in "$DMG_PATH" "$TAR_PATH"; do
  sz=$(stat -f%z "$art")
  if [[ "$sz" -gt "$MAX_BYTES" ]]; then
    echo "Artifact exceeds 30 MiB cap (${sz} > ${MAX_BYTES}): ${art}" >&2
    exit 1
  fi
  printf "%s  %d bytes  %s\n" "$(shasum -a 256 "$art" | awk '{print $1}')" "$sz" "$art"
done
