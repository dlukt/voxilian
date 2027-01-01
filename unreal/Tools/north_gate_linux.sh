#!/usr/bin/env bash
# Installed as Play-Low.sh, Play-Epic.sh, Test-Low.sh and Test-Epic.sh.
set -euo pipefail
game=$(dirname "$(realpath "$0")")
case "${0##*/}" in
  Test-Low.sh)  exec python3 -E -s -B "$game/NorthGate/review_linux.py" Low "$@" ;;
  Test-Epic.sh) exec python3 -E -s -B "$game/NorthGate/review_linux.py" Epic "$@" ;;
  Play-Low.sh)  quality=0 ;;
  Play-Epic.sh) quality=3 ;;
  *) echo "Use a North Gate launcher in the Linux package." >&2; exit 1 ;;
esac

# Set the groups before Vulkan starts, even if the last visit used a
# different preset. Do not write over the player's saved settings.
settings='[/Script/Engine.GameUserSettings]:Version=5'
settings+=',[/Script/Engine.GameUserSettings]:bUseDynamicResolution=False'
settings+=',[ScalabilityGroups]:sg.ResolutionQuality=100'
for group in ViewDistance AntiAliasing Shadow GlobalIllumination Reflection PostProcess Texture Effects Foliage Shading Landscape; do
  settings+=",[ScalabilityGroups]:sg.${group}Quality=$quality"
done
window=-windowed
if [[ ${1:-} == --fullscreen ]]; then
  window=-fullscreen
  shift
fi
exec "$game/Voxilian/Binaries/Linux/Voxilian" Voxilian "$window" -ForceRes -ResX=1920 -ResY=1080 \
  -nowrite "-ini:GameUserSettings:$settings" "$@"
