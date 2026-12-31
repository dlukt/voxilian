#!/usr/bin/env bash
# Linux entry point. The check and play commands do not need Unreal Engine.
set -euo pipefail

usage() {
  cat <<'HELP'
tools/world_editor.sh [open]        Build and open World Builder in UE 5.9
tools/world_editor.sh build         Build the Go helper and Unreal editor module
tools/world_editor.sh surfaces      Install optional CC0 materials (close UE first)
tools/world_editor.sh wall [--pan]  Compare nine wall tiles in UE, optionally record pans
tools/world_editor.sh materials [--turn]   Check seven materials, optionally record a moving light
tools/world_editor.sh materials --compare  Measure native 1K, 2K and 4K samples
tools/world_editor.sh materials --verify [--turn]   Load the checked-in Saltwind materials offline
tools/world_editor.sh materials --rebuild  Author packages in a copy without Content/Surfaces/Saltwind
tools/world_editor.sh kit [--turn]   Verify the waystation kit and render a dry fit in UE
tools/world_editor.sh kit --rebuild Author the meshes in a copy without Content/Waystation
tools/world_editor.sh site          Check the saved North Gate art against the approved draft
tools/world_editor.sh site --plan [--seed N]   Preview moves, planting and conflicts
tools/world_editor.sh site --apply [--seed N]  Fit the pieces and forest to the draft
tools/world_editor.sh site --place  Fit the shelter and forest in a copy of the pre-art level
tools/world_editor.sh check [FILE]  Check routes in a draft without UE
tools/world_editor.sh play [FILE]   Walk the draft in the offline Godot client
tools/world_editor.sh game          Play the checked North Gate map in Unreal
tools/world_editor.sh replay [--paused]  Watch the public Saltwind arrival without a server
tools/world_editor.sh online        Sign in and enter the configured world
tools/world_editor.sh package       Package the standalone Linux Development game
tools/world_editor.sh runtime       Rebuild the pinned North Gate runtime snapshot
tools/world_editor.sh runtime --update   Also update the pin after a reviewed change
tools/world_editor.sh test-walk     Walk the North Gate reference route without UE
tools/world_editor.sh test          Run Go, Godot walkthrough and UE tests

FILE defaults to worldbuilding/saltwind.json. Override UE_ROOT or VOXILIAN_GODOT
to use another local Unreal installation or Godot 4.8 binary.
HELP
}

action=${1:-open}
case "$action" in
  -h|--help|help) usage; exit 0 ;;
  runtime) if (( $# > 2 )) || { (( $# == 2 )) && [[ $2 != --update ]]; }; then usage >&2; exit 2; fi ;;
  replay) if (( $# > 2 )) || { (( $# == 2 )) && [[ $2 != --paused ]]; }; then usage >&2; exit 2; fi ;;
  wall) if (( $# > 2 )) || { (( $# == 2 )) && [[ $2 != --pan ]]; }; then usage >&2; exit 2; fi ;;
  kit) if (( $# > 2 )) || { (( $# == 2 )) && [[ ! $2 =~ ^--(turn|rebuild)$ ]]; }; then usage >&2; exit 2; fi ;;
  site)
    if (( $# == 4 )) && [[ $2 =~ ^--(plan|apply)$ && $3 == --seed && $4 =~ ^[0-9]{1,10}$ ]] &&
       (( 10#$4 <= 4294967295 )); then :
    elif (( $# > 2 )) || { (( $# == 2 )) && [[ ! $2 =~ ^--(place|plan|apply)$ ]]; }; then
      usage >&2; exit 2
    fi ;;
  materials)
    if (( $# == 3 )) && [[ $2 == --verify && $3 == --turn ]]; then :
    elif (( $# > 2 )) || { (( $# == 2 )) && [[ ! $2 =~ ^--(turn|compare|verify|rebuild)$ ]]; }; then
      usage >&2; exit 2
    fi ;;
  check|play) if (( $# > 2 )); then usage >&2; exit 2; fi ;;
  open|build|surfaces|test|test-walk|game|online|package) if (( $# > 1 )); then usage >&2; exit 2; fi ;;
  *) usage >&2; exit 2 ;;
esac
root=$(cd "$(dirname "$0")/.." && pwd)
draft="$root/worldbuilding/saltwind.json"
if [[ $action == play || $action == check ]]; then draft=$(realpath -- "${2:-$draft}"); fi
engine=${UE_ROOT:-/opt/unreal-engine}/Engine
project="$root/unreal/Voxilian.uproject"
out="$root/build/world-editor"
helper="$out/worldbuild"
export VOXILIAN_GODOT=${VOXILIAN_GODOT:-$(command -v godot || true)}
cd "$root"
mkdir -p "$out"
touch build/.gdignore

require_godot() {
  if [[ ! -x "$VOXILIAN_GODOT" || $("$VOXILIAN_GODOT" --version) != 4.8.* ]]; then
    echo "Install Godot 4.8 or set VOXILIAN_GODOT to its absolute path." >&2
    exit 1
  fi
}

go -C backend/voxilian build -mod=readonly -trimpath -o "$helper" ./tools/worldbuild
if [[ $action == online || $action == test || $action == package ]]; then
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v1 go -C auth/helper build -mod=readonly \
    -trimpath -buildvcs=false -ldflags="-s -w" -o "$out/voxilian-auth" .
fi
worldbuild() {
  "$helper" -backend "$root/backend/voxilian" -draft "${2:-$draft}" -mode "$1"
}

runtime_snapshot() (
  local dir="$root/unreal/Content/WorldData" config="$root/unreal/Config/DefaultGame.ini"
  local file hash expected
  mkdir -p "$dir" || return 1
  file=$(mktemp "$dir/.NorthGate.XXXXXXXX") || return 1
  trap 'rm -f -- "$file"' EXIT
  worldbuild runtime "$root/worldbuilding/north_gate.json" > "$file" || return 1
  hash=$(sha1sum < "$file") || return 1
  hash=${hash%% *}
  expected=$(awk '/^\[Voxilian\.NorthGate\]$/ { getline; if (sub(/^SnapshotHash=/, "")) print }' "$config") || return 1
  if [[ ! $expected =~ ^[0-9a-f]{40}$ ]]; then
    echo "Missing or invalid North Gate snapshot pin in $config" >&2
    return 1
  fi
  if [[ $hash != "$expected" && ${1:-} != --update ]]; then
    echo "North Gate snapshot is stale. Review the draft, then run bash tools/world_editor.sh runtime --update." >&2
    return 1
  fi
  mv -fT -- "$file" "$dir/NorthGate.vxw" || return 1
  if [[ $hash != "$expected" ]]; then
    sed -i "/^\[Voxilian\.NorthGate\]$/{n;s/^SnapshotHash=$expected$/SnapshotHash=$hash/;}" "$config" || return 1
  fi
  echo "North Gate runtime snapshot $hash"
)

verify_walk() {
  local file="$root/worldbuilding/$1.json" script=$2
  local snapshot="$out/$1.verify.json" log="$out/$1.godot.log"
  worldbuild check "$file"
  worldbuild play "$file" > "$snapshot"
  "$VOXILIAN_GODOT" --headless --path "$root" --script "res://tools/$script.gd" \
    -- "$snapshot" --verify 2>&1 | tee "$log"
  if grep -Eq '^[[:space:]]*(SCRIPT ERROR|SHADER ERROR|ERROR|Parse Error):' "$log" ||
      ! grep -q '^World Builder walkthrough OK' "$log"; then
    exit 1
  fi
  if [[ $1 == north_gate ]]; then
    grep -q '^North Gate movement OK' "$log" && grep -q '^North Gate OK' "$log" || exit 1
  fi
}

case "$action" in
  runtime) runtime_snapshot "${2:-}"; exit ;;
  site) if [[ ${2:-} != --plan ]]; then runtime_snapshot; fi ;;
  build|test|game|package|kit) runtime_snapshot ;;
  open)
    if ! runtime_snapshot; then
      echo "Opening World Builder without a fresh runtime export. Draft editing remains available." >&2
    fi ;;
  check) worldbuild check; exit ;;
  test-walk)
    require_godot
    verify_walk north_gate north_gate_walk
    exit ;;
  play)
    require_godot
    snapshot=$(mktemp "$out/play.XXXXXXXX")
    trap 'rm -- "$snapshot"' EXIT
    worldbuild play > "$snapshot"
    "$VOXILIAN_GODOT" --path "$root" --script res://tools/world_preview.gd -- "$snapshot"
    exit ;;
esac

build="$engine/Build/BatchFiles/Linux/Build.sh"
binaries="$engine/Binaries/Linux"
if [[ ! -x "$build" || ! -x "$binaries/UnrealEditor" ]]; then
  echo "Unreal Engine 5.9 was not found. Set UE_ROOT to the directory containing Engine/." >&2
  exit 1
fi
"$build" VoxilianEditor Linux Development -Project="$project" -WaitMutex -MaxParallelActions=8

run_unreal() {
  local log=$1
  shift
  if ! "$binaries/UnrealEditor-Cmd" "$project" -unattended -nosound -nosplash -nop4 \
      -NoAnalytics -NoLiveCoding -stdout -FullStdOutLogOutput "$@" > "$log" 2>&1; then
    # Exit messages can bury the failing assertion or import error.
    grep -E 'Log[^[:space:]]+: (Error|Fatal):|Assertion failed|Fatal error|Unhandled Exception' "$log" \
      | tail -40 >&2 || tail -10 "$log" >&2
    echo "Full log in $log" >&2
    exit 1
  fi
}

case "$action" in
  open) exec "$binaries/UnrealEditor" "$project" -VoxilianWorld -NoLiveCoding ;;
  game) exec "$binaries/UnrealEditor" "$project" -game -windowed -ResX=1280 -ResY=720 -NoLiveCoding ;;
  online)
    exec "$binaries/UnrealEditor" "$project" '/Engine/Maps/Entry?game=Online' -game \
      -windowed -ResX=1280 -ResY=720 -NoLiveCoding ;;
  replay)
    options=()
    if [[ ${2:-} == --paused ]]; then options+=(-ArrivalPaused); fi
    exec "$binaries/UnrealEditor" "$project" '/Engine/Maps/Entry?game=Saltwind' -game \
      -windowed -ResX=1280 -ResY=720 -NoLiveCoding "${options[@]}" ;;
  package) exec bash unreal/Tools/package_linux.sh "$engine" "$project" "$out" ;;
  site)
    site=$(mktemp -d "$out/site.XXXXXXXX")
    export VOXILIAN_SITE_OUTPUT="$site"
    export VOXILIAN_SITE_MODE="${2:---verify}"
    export VOXILIAN_SITE_SEED="${4:-}"
    worldbuild preview "$root/worldbuilding/north_gate.json" > "$site/preview.json"
    # Reading saved transforms and light settings needs no Vulkan device.
    rendering=(-nullrhi)
    if [[ $VOXILIAN_SITE_MODE == --plan ]]; then
      worldbuild runtime "$root/worldbuilding/north_gate.json" > "$site/NorthGate.vxw"
    fi
    if [[ $VOXILIAN_SITE_MODE == --place ]]; then
      if [[ -e unreal/Content/NorthGate || -e unreal/Content/Woodland ]]; then
        echo "Forecourt or forest already present. Place only in a copy of the pre-art level." >&2
        exit 1
      fi
      python3 -B unreal/Tools/prepare_court.py "$site/court.bin"
      python3 -B unreal/Tools/prepare_woodland.py
      rendering=(-RenderOffscreen -AllowCommandletRendering -vulkan)
    fi
    run_unreal "$site/site.log" "${rendering[@]}" \
      -run=pythonscript -script="$root/unreal/Tools/north_gate_site.py"
    grep -q "North Gate site verified" "$site/site.log" || { echo "Check $site/site.log" >&2; exit 1; }
    if [[ -f $site/fit.json ]]; then
      grep -E 'North Gate (import|scatter):' "$site/site.log"
    fi
    echo "North Gate site verification: $site/site.log" ;;
  kit)
    kit=$(mktemp -d "$out/waystation.XXXXXXXX")
    export VOXILIAN_KIT_OUTPUT="$kit"
    export VOXILIAN_KIT_MODE="${2:---verify}"
    if [[ $VOXILIAN_KIT_MODE == --rebuild ]]; then
      command -v rsvg-convert >/dev/null || { echo "Install librsvg to compile the limestone mask." >&2; exit 1; }
      rsvg-convert -o "$kit/T_SW_Shell.png" unreal/Art/Saltwind/shell-fossils.svg
    fi
    if [[ $VOXILIAN_KIT_MODE == --turn ]]; then
      command -v ffmpeg >/dev/null || { echo "Install FFmpeg with libx264 to record the orbit." >&2; exit 1; }
    fi
    run_unreal "$kit/kit.log" -RenderOffscreen -AllowCommandletRendering -vulkan \
      -run=pythonscript -script="$root/unreal/Tools/waystation_kit.py"
    grep -q "Waystation kit complete" "$kit/kit.log" || { echo "Check $kit/kit.log" >&2; exit 1; }
    if [[ $VOXILIAN_KIT_MODE == --turn ]]; then
      ffmpeg -v error -xerror -nostdin -framerate 24 -i "$kit/turn-%03d.png" \
        -an -c:v libx264 -crf 15 -pix_fmt yuv420p -movflags +faststart "$kit/turn.mp4"
    fi
    echo "Waystation kit output: $kit" ;;
  materials)
    materials=$(mktemp -d "$out/materials.XXXXXXXX")
    export VOXILIAN_MATERIAL_OUTPUT="$materials"
    export VOXILIAN_MATERIAL_TURN=0
    if [[ ${2:-} == --turn || ${3:-} == --turn ]]; then
      command -v ffmpeg >/dev/null || { echo "Install FFmpeg with libx264 to record the light." >&2; exit 1; }
      export VOXILIAN_MATERIAL_TURN=1
    fi
    run_study() {
      run_unreal "$materials/study.log" -RenderOffscreen -AllowCommandletRendering -vulkan \
        -run=pythonscript -script="$root/unreal/Tools/saltwind_$1.py"
      grep -q "Saltwind $2 complete" "$materials/study.log" || { echo "Check $materials/study.log" >&2; exit 1; }
      if [[ $VOXILIAN_MATERIAL_TURN == 1 ]]; then
        ffmpeg -v error -xerror -nostdin -framerate 24 -i "$materials/turn-%03d.png" \
          -an -c:v libx264 -crf 15 -pix_fmt yuv420p -movflags +faststart "$materials/turn.mp4"
      fi
    }
    if [[ ${2:-} == --verify ]]; then
      export VOXILIAN_MATERIAL_MODE=verify
      run_study assets "package verification"
      echo "Saved material captures: $materials"
      exit
    fi
    python3 -B -c 'import numpy, PIL.Image' || { echo "Install NumPy and Pillow in system Python or a virtual environment." >&2; exit 1; }
    if [[ ${2:-} == --rebuild ]]; then
      if [[ -e unreal/Content/Surfaces/Saltwind ]]; then
        echo "Saltwind assets already present. Rebuild only in a separate copy without this folder." >&2
        exit 1
      fi
      mkdir -p unreal/Saved/Saltwind/Maps
      python3 -B unreal/Tools/saltwind_maps.py unreal/Saved/Saltwind/Maps --size selected
      export VOXILIAN_MATERIAL_MODE=build
      run_study assets "package build"
      echo "Created unreal/Content/Surfaces/Saltwind"
      exit
    fi
    if [[ ${2:-} == --compare ]]; then
      for size in 1k 2k 4k; do
        python3 -B unreal/Tools/saltwind_sources.py --size "$size"
        mkdir "$materials/$size"
        python3 -B unreal/Tools/saltwind_maps.py "$materials/$size" --size "$size"
      done
      run_study resolution "resolution captures"
      python3 -B unreal/Tools/saltwind_check.py "$materials" --resolutions > "$materials/metrics.json"
      echo "Resolution captures: $materials"
      exit
    fi
    python3 -B unreal/Tools/saltwind_sources.py
    python3 -B unreal/Tools/saltwind_maps.py "$materials"
    run_study study "material captures"
    python3 -B unreal/Tools/saltwind_check.py "$materials" > "$materials/metrics.json"
    echo "Material captures: $materials" ;;
  wall)
    command -v magick >/dev/null || { echo "Install ImageMagick 7 to prepare the wall sample." >&2; exit 1; }
    export VOXILIAN_WALL_PAN=0
    if [[ ${2:-} == --pan ]]; then
      command -v ffmpeg >/dev/null || { echo "Install FFmpeg with libx264 for the pans." >&2; exit 1; }
      export VOXILIAN_WALL_PAN=1
    fi
    python3 -B unreal/Tools/saltwind_sources.py
    wall=$(mktemp -d "$out/wall.XXXXXXXX")
    export VOXILIAN_WALL_OUTPUT="$wall"
    magick docs/media/saltwind/shell-limestone.png -filter Lanczos -resize 1024x1024 -strip "PNG24:$wall/Study.png"
    run_unreal "$wall/wall.log" -RenderOffscreen -AllowCommandletRendering -vulkan \
      -run=pythonscript -script="$root/unreal/Tools/wall_study.py"
    grep -q 'Saltwind wall captures complete' "$wall/wall.log" || { echo "Check $wall/wall.log" >&2; exit 1; }
    python3 -B unreal/Tools/wall_metrics.py "$wall" > "$wall/metrics.json"
    if [[ $VOXILIAN_WALL_PAN == 1 ]]; then
      for variant in scan image relief; do
        ffmpeg -v error -xerror -nostdin -framerate 24 -i "$wall/$variant-%03d.png" -frames:v 96 \
          -an -c:v libx264 -crf 15 -pix_fmt yuv420p -movflags +faststart "$wall/$variant.mp4"
      done
    fi
    echo "Wall captures: $wall" ;;
  build) exit 0 ;;
  surfaces)
    python3 unreal/Tools/surfaces.py
    run_unreal "$out/surfaces.log" -RenderOffscreen -AllowCommandletRendering -vulkan \
      -run=pythonscript -script="$root/unreal/Tools/surfaces.py"
    if ! grep -F 'Voxilian surfaces ready' "$out/surfaces.log"; then
      echo "Material installation did not finish. See $out/surfaces.log." >&2
      exit 1
    fi ;;
  test)
    require_godot
    python3 -B unreal/Tools/world_v1.py --check
    python3 -B -m unittest discover -s unreal/Tools -p 'test_*.py'
    go -C backend/voxilian test -count=1 ./tools/worldbuild ./internal/world
    go -C auth/helper test -count=1 ./...
    "$VOXILIAN_GODOT" --headless --path "$root" --script res://testdata/world/contract.gd 2>&1 | tee "$out/world-v1.log"
    if grep -Eq '^[[:space:]]*(SCRIPT ERROR|ERROR|Parse Error):' "$out/world-v1.log" ||
        ! grep -q '^world manifest, portal, chunk and 88 generated terrain vectors passed' "$out/world-v1.log"; then
      echo "World v1 checks failed. See $out/world-v1.log." >&2
      exit 1
    fi
    verify_walk saltwind world_preview
    verify_walk north_gate north_gate_walk
    report=$(mktemp -d "$out/tests.XXXXXXXX")
    worldbuild preview "$root/worldbuilding/north_gate.json" > "$report/preview.json"
    VOXILIAN_SITE_OUTPUT="$report" VOXILIAN_SITE_MODE=--rehearse \
      run_unreal "$report/import.log" -nullrhi -run=pythonscript -script="$root/unreal/Tools/north_gate_site.py"
    grep -F 'North Gate forest rehearsal passed' "$report/import.log"
    grep -F 'North Gate import rehearsal passed' "$report/import.log"
    run_unreal "$out/automation.log" -nullrhi '-ExecCmds=Automation RunTests Voxilian.;SoftQuit' \
      -ReportExportPath="$report"
    run_unreal "$out/game.log" -game -nullrhi '-ExecCmds=Automation RunTests Voxilian.Runtime.;SoftQuit' \
      -ReportExportPath="$report/game"
    run_unreal "$out/greybox.log" -game -nullrhi -NorthGateGreybox \
      '-ExecCmds=Automation RunTests Voxilian.Runtime.;SoftQuit' -ReportExportPath="$report/greybox"
    "$VOXILIAN_GODOT" --headless --path "$root" --script res://tools/check_arrival.gd \
      > "$report/arrival.godot.log" 2>&1 || { tail -12 "$report/arrival.godot.log" >&2; exit 1; }
    run_unreal "$out/replay.log" '/Engine/Maps/Entry?game=Saltwind' -game -nullrhi -ArrivalPaused -SaltwindAudit \
      '-ExecCmds=Automation RunTests Voxilian.Saltwind.;SoftQuit' -ReportExportPath="$report/replay"
    run_unreal "$out/online.log" '/Engine/Maps/Entry?game=Online' -game -nullrhi \
      '-ExecCmds=Automation RunTests Voxilian.Online.;SoftQuit' -ReportExportPath="$report/online"
    python3 -B unreal/Tools/compare_arrival.py "$report/arrival.godot.log" "$out/replay.log"
    python3 - "$report" <<'PY'
import json
import sys
from pathlib import Path

def verify(path, required, log):
    if not path.exists():
        sys.exit(f"Unreal did not produce a test report. Check build/world-editor/{log}.")
    report = json.loads(path.read_text(encoding="utf-8-sig"))
    passed = {test["fullTestPath"] for test in report["tests"] if test["state"] == "Success"}
    if required - passed or report["failed"] or len(passed) != len(report["tests"]):
        sys.exit(f"Unreal checks incomplete. See {path}")
    return len(passed)

root = Path(sys.argv[1])
required = {"Voxilian.Atlas." + test for test in ("Coordinates", "Draft", "Plan", "Scene", "Relief", "Bookmarks", "Site")}
required.update("Voxilian.Runtime." + test for test in ("NorthGateData", "MovementV1", "WalkTiming", "NorthGateRain", "NorthGateCover"))
required.update("Voxilian.Runtime.Protocol." + test for test in (
    "ArrivalFrames", "Bounds", "ClientHello", "Entries", "Fixtures", "RuntimeWelcome", "Utf8", "Welcome",
))
required.update("Voxilian.Runtime.WorldV1." + test for test in ("Address", "Classic", "Portals", "Procedural"))
required.update("Voxilian.Runtime.Arrival." + test for test in ("Baseline", "Playback", "Reject", "Coverage", "Recovery"))
required.update("Voxilian.Runtime.Online." + test for test in ("Requests", "Account", "Failures", "Companion", "RenewalRetry", "Broadcasts"))
required.update("Voxilian.Runtime.Online.Market." + test for test in ("Company", "Purchase", "Reach", "Renewal"))
required.add("Voxilian.Runtime.Online.Gate.Journey")
editor = verify(root / "index.json", required, "automation.log")
play = {"Voxilian.Runtime.NorthGateStart", "Voxilian.Runtime.NorthGateDaylight", "Voxilian.Runtime.NorthGateTime",
        "Voxilian.Runtime.NorthGateWeather"}
game = verify(root / "game/index.json", play, "game.log")
greybox = verify(root / "greybox/index.json", play, "greybox.log")
replay = verify(root / "replay/index.json", {"Voxilian.Saltwind.Scene"}, "replay.log")
online = verify(root / "online/index.json", {"Voxilian.Online.Start", "Voxilian.Online.Terrain"}, "online.log")
print(f"Unreal passed {editor} editor, {game} game, {greybox} greybox, {replay} replay and {online} online tests. Reports in {root}")
PY
    ;;
esac
