#!/usr/bin/env bash
# Build the notices from exactly the desktop helper dependencies for GOOS and GOARCH.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
go_license="$(go env GOROOT)/LICENSE"
if [[ ! -r $go_license ]]; then go_license=/usr/share/licenses/go/LICENSE; fi
{
  printf '\nVoxilian sign-in helper   %s\n\n' "$(go env GOVERSION)"
  cat "$go_license"
  go -C "$root/auth/helper" list -deps -mod=readonly \
    -f '{{if .Module}}{{if not .Module.Main}}{{.Module.Path}} {{.Module.Version}} {{.Module.Dir}}{{end}}{{end}}' . \
    | LC_ALL=C sort -u | while read -r name version dir; do
      printf '\n%s %s\n\n' "$name" "$version"
      if [[ -r $dir/LICENSE.txt ]]; then cat "$dir/LICENSE.txt"; else cat "$dir/LICENSE"; fi
      if [[ -r $dir/NOTICE ]]; then cat "$dir/NOTICE"; fi
    done
}
