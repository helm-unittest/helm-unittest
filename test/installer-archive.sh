#!/usr/bin/env sh
# Run with: sh test/installer-archive.sh [linux|windows]
# Uses synthetic release archives and stays offline.
set -eu

repo=$(CDPATH= cd "$(dirname "$0")/.." && pwd)
scratch=$(mktemp -d "${TMPDIR:-/tmp}/helm-unittest-install.XXXXXX")
trap 'rm -rf "$scratch"' EXIT

# Redirect the installer's fixed download directory before running its hook.
sed -e 's|/tmp/_dist|${FIXTURE_DOWNLOAD_ROOT:?}/_dist|g' \
    -e 's|^  cd /tmp$|  cd "${FIXTURE_DOWNLOAD_ROOT:?}"|' \
    "$repo/install-binary.sh" > "$scratch/install.sh"
if grep -Eq '/tmp/_dist|cd /tmp' "$scratch/install.sh"; then
  echo "The installer download directory was not isolated" >&2
  exit 1
fi

mkdir "$scratch/bin"
cat > "$scratch/bin/uname" <<'SH'
#!/usr/bin/env sh
case "${1:-}" in
  -m) printf '%s\n' x86_64 ;;
  *) printf '%s\n' "$FIXTURE_UNAME" ;;
esac
SH
cat > "$scratch/bin/curl" <<'SH'
#!/usr/bin/env sh
set -eu
test "$FIXTURE_ALLOW_DOWNLOAD" = 1
for url do :; done
case "$url" in
  */"$FIXTURE_ARCHIVE") cp "$FIXTURE_ASSETS/$FIXTURE_ARCHIVE" . ;;
  */helm-unittest-checksum.sha) cat "$FIXTURE_ASSETS/checksums" ;;
  *) exit 1 ;;
esac
SH
# MSYS resolves a command without a suffix to the .exe file.
cat > "$scratch/bin/untt-windows-amd64" <<'SH'
#!/usr/bin/env sh
exec "$HELM_PLUGIN_DIR/untt-windows-amd64.exe" "$@"
SH
chmod +x "$scratch/bin/uname" "$scratch/bin/curl" "$scratch/bin/untt-windows-amd64"

check_platform() (
  platform=$1
  fixture=$scratch/$platform
  binary=untt-$platform-amd64
  FIXTURE_UNAME=Linux
  if [ "$platform" = windows ]; then
    binary=$binary.exe
    FIXTURE_UNAME=MINGW64_NT
  fi

  plugin="$fixture/plugin directory"
  mkdir -p "$plugin" "$fixture/package" "$fixture/download"
  for file in README.md LICENSE; do
    printf 'checkout %s\n' "$file" > "$plugin/$file"
    printf 'release %s\n' "$file" > "$fixture/package/$file"
  done
  printf 'version: "1.0.0"\n# checkout metadata\n' > "$plugin/plugin.yaml"
  printf 'version: "1.0.0"\n# release metadata\n' > "$fixture/package/plugin.yaml"
  printf '%s\n' '#!/usr/bin/env sh' 'test "$1" = -h' > "$fixture/package/$binary"
  chmod +x "$fixture/package/$binary"

  FIXTURE_ARCHIVE=helm-unittest-$platform-amd64-1.0.0.tgz
  tar -czf "$fixture/$FIXTURE_ARCHIVE" -C "$fixture/package" "$binary" README.md LICENSE plugin.yaml
  if command -v sha256sum >/dev/null 2>&1; then
    digest=$(sha256sum "$fixture/$FIXTURE_ARCHIVE" | cut -d ' ' -f 1)
  else
    digest=$(shasum -a 256 "$fixture/$FIXTURE_ARCHIVE" | cut -d ' ' -f 1)
  fi
  printf '%s *./_dist/%s\n' "$digest" "$FIXTURE_ARCHIVE" > "$fixture/checksums"

  export PATH="$scratch/bin:$PATH" HELM_PLUGIN_DIR="$plugin" SKIP_BIN_INSTALL=0 SKIP_BIN_DOWNLOAD=0
  export FIXTURE_UNAME FIXTURE_ARCHIVE FIXTURE_DOWNLOAD_ROOT="$fixture/download" FIXTURE_ASSETS="$fixture"
  FIXTURE_ALLOW_DOWNLOAD=1 sh "$scratch/install.sh"
  cmp "$plugin/$binary" "$fixture/package/$binary"
  for file in README.md LICENSE; do
    if ! grep -qFx "checkout $file" "$plugin/$file"; then
      echo "The $platform installer overwrote $file" >&2
      exit 1
    fi
  done
  grep -Fx '# checkout metadata' "$plugin/plugin.yaml"
  FIXTURE_ALLOW_DOWNLOAD=0 sh "$scratch/install.sh"
  printf '%s\n' "$platform installer preserves checkout files and reuses the binary"
)

case "${1:-all}" in
  linux) check_platform linux ;;
  windows) check_platform windows ;;
  all)
    check_platform linux
    check_platform windows
    ;;
  *) exit 2 ;;
esac
