#!/usr/bin/env bash
# Usage: tools/build_client.sh [--windows] [--pack-only | --lan PATH/lan.json]
set -euo pipefail

target=linux
preset=Linux
game=Voxilian.x86_64
helper=voxilian-auth
pack_only=false
profile=
while (( $# )); do
  case "$1" in
    --windows)
      target=windows
      preset="Windows Desktop"
      game=Voxilian.exe
      helper=voxilian-auth.exe ;;
    --pack-only) pack_only=true ;;
    --lan) profile=$(realpath "${2:?Expected path to lan.json}"); shift ;;
    *) echo "Unknown build option: $1" >&2; exit 2 ;;
  esac
  shift
done
if [[ -n $profile ]] && "$pack_only"; then
  echo "Use --lan with a full desktop export." >&2
  exit 2
fi

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
godot --version | grep -E '^4\.8\.stable\.'
python3 tools/client_catalog.py --check
stage=$(mktemp -d)
trap 'rm -r -- "$stage"' EXIT
out="$root/build/$target${profile:+-lan}"
archive="Voxilian-$target-x86_64${profile:+-LAN}.zip"
mkdir -p "$out"
touch build/.gdignore

# Export only vetted runtime inputs. In particular don't import local backend
# deployments, private files, user-installed tooling or the reference tree.
project="$stage/client"
mkdir -p "$project"
cp --parents project.godot export_presets.cfg icon.svg icon.svg.import \
  auth/desktop.gd auth/desktop.gd.uid backend/voxilian/world.toml \
  backend/voxilian/seed/world/{arches,atlas,coast,growth,nodes,roads}.toml \
  backend/voxilian/seed/world/{saltwind,settlements,underworld,vault_floors,vaults,wilds}.toml \
  testdata/world/chunk_v1.hex testdata/replay/saltwind.hex "$project"
find app net ui view world -type f \( -name '*.gd' -o -name '*.uid' \
  -o -name '*.gdshader' -o -name '*.tscn' -o -name '*.tres' \) \
  -exec cp --parents -t "$project" -- {} +

check_run() {
  timeout 120s "$@" > "$stage/log" 2>&1 || { cat "$stage/log"; return 1; }
  if grep -Eq '^[[:space:]]*(SCRIPT ERROR|SHADER ERROR|ERROR|Parse Error):' "$stage/log"; then
    cat "$stage/log"
    return 1
  fi
}
check_run godot --headless --path "$project" --import
if "$pack_only"; then
  check_run godot --headless --path "$project" --export-pack "$preset" "$stage/check.pck"
  pack="$stage/check.pck"
else
  export CGO_ENABLED=0 GOOS="$target" GOARCH=amd64 GOAMD64=v1
  go -C auth/helper build -mod=readonly -trimpath -buildvcs=false -ldflags="-s -w" \
    -o "$stage/$helper" .
  check_run godot --headless --path "$project" --export-release "$preset" "$stage/$game"
  pack="$stage/Voxilian.pck"
fi

cd "$stage"
check_run godot --headless --main-pack "$pack" --script "$root/tools/check_package.gd" -- "$stage/NOTICES.txt"
grep '^Desktop package contents verified' "$stage/log"
grep -q 'Godot Engine contributors' NOTICES.txt
check_run godot --headless --main-pack "$pack" --fixed-fps 60 --quit-after 300
if "$pack_only"; then
  exit 0
fi
extras=()
if [[ $target == linux ]]; then
  check_run "$stage/$game" --headless --fixed-fps 60 --quit-after 300
else
  windows_launcher() {
    printf '%s\r\n' '@echo off' 'cd /d "%~dp0"' \
      'start "" "%~dp0Voxilian.exe" --windowed --resolution 960x540 --max-fps 30 --rendering-method gl_compatibility --rendering-driver opengl3_angle'"$2" \
      > "$1"
    extras+=("$1")
  }
  windows_launcher "Low graphics.cmd" ""
  windows_launcher "Remote desktop.cmd" " -- --remote-look"
  # Official Windows templates include ANGLE. Also support split builds.
  for dll in libEGL.dll libGLESv2.dll; do
    if [[ -s $dll ]]; then extras+=("$dll"); fi
  done
fi
if [[ -n $profile ]]; then
  # Copy only the address and public leaf certificate, never the state folder.
  python3 "$root/tools/lan/world.py" profile "$profile" > lan.json
  extras+=(lan.json)
fi
go_license="$(go env GOROOT)/LICENSE"
if [[ ! -r $go_license ]]; then go_license=/usr/share/licenses/go/LICENSE; fi
{
  printf '\nVoxilian sign-in helper   %s\n\n' "$(go env GOVERSION)"
  cat "$go_license"
  go -C "$root/auth/helper" list -deps -mod=readonly \
    -f '{{if .Module}}{{if not .Module.Main}}{{.Module.Path}} {{.Module.Version}} {{.Module.Dir}}{{end}}{{end}}' . \
    | LC_ALL=C sort -u | while read -r name version dir; do
      printf '\n%s %s\n\n' "$name" "$version"
      cat "$dir/LICENSE"
      if [[ -r $dir/NOTICE ]]; then cat "$dir/NOTICE"; fi
    done
} >> NOTICES.txt
cp "$root/docs/client-guide.md" README.md
install -m 755 "$game" "$helper" "$out/"
install -m 644 Voxilian.pck README.md NOTICES.txt "${extras[@]}" "$out/"
zip -q -9 -X "$archive" "$game" "$helper" Voxilian.pck README.md NOTICES.txt "${extras[@]}"
mv "$archive" "$root/build/"
echo "Built $root/build/$archive"
