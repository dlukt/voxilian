#!/usr/bin/env bash
# Called by tools/world_editor.sh after the snapshot and editor are built.
set -euo pipefail
engine=$(realpath "$1")
project=$2
out=$3
uat="$engine/Build/BatchFiles/RunUAT.sh"
if [[ ! -x "$uat" || $(uname -m) != x86_64 ]]; then
  echo "Packaging requires Linux x86-64 and Unreal AutomationTool." >&2
  exit 1
fi

# Installed builds may still write generated headers below Engine. Keep
# the shared installation untouched when it is read-only for this user.
runner=()
if [[ ! -w "$engine/Intermediate/Build" || ! -w "$engine/Programs/AutomationTool/Saved" ]]; then
  if ! command -v bwrap >/dev/null || ! grep -q -- '--overlay-src' < <(bwrap --help); then
    echo "Use a writable UE_ROOT or install bubblewrap with overlay support." >&2
    exit 1
  fi
  overlay=$(mktemp -d "$out/engine.XXXXXXXX")
  cleanup_overlay() {
    # OverlayFS creates this private directory with mode 000.
    if [[ -d "$overlay/work/work" ]]; then chmod u+rwx -- "$overlay/work/work"; fi
    rm -rf -- "$overlay"
  }
  trap cleanup_overlay EXIT
  upper="$overlay/upper"
  mkdir -p "$overlay/work" "$upper/Engine"/{Intermediate/UbtRuns,Saved,Programs/AutomationTool/Saved}
  # Mirror only directory names, so UBT can create its own intermediates
  # while still reading the installed engine's headers and libraries.
  (
    cd "$engine/.."
    find Engine/Intermediate/Build Engine/Plugins -type d \
      \( -path '*/Intermediate/Build' -o -path '*/Intermediate/Build/*' \) -print0
  ) | (cd "$upper" && xargs -0 -r mkdir -p --)
  install=$(dirname "$engine")
  runner=(bwrap --dev-bind / / --overlay-src "$install" --overlay "$upper" "$overlay/work" "$install" --)
fi

# An empty, unique archive prevents an obsolete pak or sidecar from a
# previous run being mistaken for part of the current package.
archive=$(mktemp -d "$out/package.XXXXXXXX")
"${runner[@]}" "$uat" -nocompileuat -nocompile BuildCookRun -project="$project" \
  -noP4 -unattended -utf8output -platform=Linux -clientconfig=Development \
  -build -skipbuildeditor -cook -map=/Game/Maps/NorthGate+/Engine/Maps/Entry -stage -pak -iostore \
  -package -archive -nodebuginfo -archivedirectory="$archive"

game="$archive/Linux"
manifest="$game/Manifest_UFSFiles_Linux.txt"
if [[ ! -x "$game/Voxilian.sh" || ! -x "$game/Voxilian/Binaries/Linux/Voxilian" ]] ||
    ! grep -Fq 'Voxilian/Content/Maps/NorthGate.umap' "$manifest" ||
    ! grep -Fq 'Voxilian/Content/PipelineCaches/Linux/Voxilian_SF_VULKAN_SM6.stable.upipelinecache' "$manifest" ||
    ! grep -Fq 'Voxilian/Content/Weather/SM_SW_RoadLamp.uasset' "$manifest" ||
    ! grep -Fq 'Voxilian/Content/Weather/M_NG_Opal.uasset' "$manifest" ||
    ! grep -Fq 'Voxilian/Content/WorldData/NorthGate.vxw' "$manifest" ||
    ! grep -Fq 'Engine/Content/Maps/Entry.umap' "$manifest" ||
    ! grep -Fq 'Voxilian/Content/WorldData/Waystation.png' "$manifest" ||
    ! grep -Fq 'Voxilian/Content/WorldData/Saltwind.hex' "$manifest"; then
  echo "Missing Linux executable, map or runtime data in $game." >&2
  exit 1
fi
for material in WetGround WetPaving Outside Crown Bough Shower; do
  if ! grep -Fq "Voxilian/Content/Weather/M_NG_$material.uasset" "$manifest"; then
    echo "Missing North Gate weather material M_NG_$material in $game." >&2
    exit 1
  fi
done
if grep -Eiq 'Voxilian/Content/(PreviewSurfaces/|Maps/Saltwind\.umap)' "$manifest"; then
  echo "Unexpected editor content in $manifest." >&2
  exit 1
fi
install -m 755 "$out/voxilian-auth" "$game/Voxilian/Binaries/Linux/voxilian-auth"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v1 bash "$(dirname "$project")/../tools/helper_notices.sh" \
  > "$game/Helper-Notices.txt"
cat > "$game/Online.sh" <<'ONLINE'
#!/usr/bin/env bash
set -eu
exec "$(dirname "$(realpath "$0")")/Voxilian.sh" '/Engine/Maps/Entry?game=Online' "$@"
ONLINE
chmod +x "$game/Online.sh"
echo "Online game: $game/Online.sh"
cat > "$game/Saltwind.sh" <<'REPLAY'
#!/usr/bin/env bash
set -eu
exec "$(dirname "$(realpath "$0")")/Voxilian.sh" '/Engine/Maps/Entry?game=Saltwind' "$@"
REPLAY
chmod +x "$game/Saltwind.sh"
echo "Recorded Saltwind arrival: $game/Saltwind.sh"
tools=$(dirname "$project")/Tools
kit="$game/NorthGate"
install -d "$kit"
install -m 644 "$tools"/{measure_linux.py,review_linux.py} "$kit/"
install -m 644 "$tools/north_gate_linux.txt" "$game/NorthGate-README.txt"
revision=$(git -C "$tools" rev-parse --verify HEAD 2>/dev/null || echo unknown)
if [[ "$revision" != unknown && -n $(git -C "$tools" status --porcelain) ]]; then
  revision+=-modified
fi
printf '%s\n' "$revision" > "$kit/revision.txt"
for action in Play Test; do
  for quality in Low Epic; do
    install -m 755 "$tools/north_gate_linux.sh" "$game/$action-$quality.sh"
  done
done
echo "North Gate presets and offline tests: $game/NorthGate-README.txt"
echo "Standalone Linux game: $game/Voxilian.sh"
