#!/usr/bin/env bash
# Package one comparison build in a new copy. No changes to the working level.
set -euo pipefail

case "${1:-}" in
  control|tree-lods|rock-lods|rock-actors|cover-lods|cover-nanite|kit-lods|kit-instances) ;;
  *) echo "Choose control, tree-lods, rock-lods, rock-actors, cover-lods, cover-nanite, kit-lods or kit-instances." >&2
     exit 2 ;;
esac
[[ $# == 1 ]] || exit 2

root=$(cd "$(dirname "$0")/../.." && pwd)
cache=${XDG_CACHE_HOME:-$HOME/.cache}
mkdir -p "$cache"
work=$(mktemp -d "$cache/voxilian-forest-$1.XXXXXXXX")
echo "Study copy: $work"
cd "$root"
# Include current edits to tracked sources. Omit local art caches and build products.
git ls-files -z -- unreal tools backend auth worldbuilding testdata docs/media/saltwind-waystation-concept.png |
  tar --null -T - -cf - | tar -xf - -C "$work"

cd "$work"
bash tools/world_editor.sh build
editor=${UE_ROOT:-/opt/unreal-engine}/Engine/Binaries/Linux/UnrealEditor-Cmd
project="$work/unreal/Voxilian.uproject"
# StaticMeshEditorSubsystem needs the full editor even without a render device.
study() {
  local log="$work/$2.log"
  if ! VOXILIAN_STUDY_COPY="$work" VOXILIAN_STUDY_CASE="$1" VOXILIAN_STUDY_PHASE="$2" \
      "$editor" "$project" -nullrhi -NoRestore -NoSaveConfig -NoAnalytics -NoLiveCoding \
      -unattended -nop4 -nosound -nosplash -UserDir="$work/build/user" -stdout -FullStdOutLogOutput \
      -ExecutePythonScript="$work/unreal/Tools/study_forest.py" > "$log" 2>&1; then
    grep -E 'Error: |Fatal error|Traceback' "$log" | tail -15 >&2 || true
    echo "Check $log" >&2
    exit 1
  fi
}

# On a fresh reduction UE can report zero screen sizes until the mesh reloads.
# Read the saved LODs from disk in a second process before packaging.
if [[ "$1" != cover-nanite ]]; then
  study "$1" geometry
fi
study "$1" study
[[ -s "$work/study.json" ]] || { echo "Check $work/study.log" >&2; exit 1; }
echo "Mesh inventory: $work/study.json"
bash tools/world_editor.sh package
