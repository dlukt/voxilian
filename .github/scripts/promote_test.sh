#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export PATH="$work:$PATH" LOG="$work/calls"
export GITHUB_REPOSITORY=dlukt/voxilian GITHUB_EVENT_NAME=push GITHUB_REF=refs/heads/main
export GITHUB_SHA=1111111111111111111111111111111111111111
export DIGEST=sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
export TIP="$GITHUB_SHA" RESULT="$DIGEST"

cat >"$work/gh" <<'STUB'
#!/usr/bin/env bash
set -eu
[[ $* == 'api repos/dlukt/voxilian/git/ref/heads/main --jq .object.sha' ]]
echo "$TIP"
STUB
cat >"$work/docker" <<'STUB'
#!/usr/bin/env bash
set -eu
echo "$*" >>"$LOG"
case "$3" in
    create) [[ $* == "buildx imagetools create --tag ghcr.io/dlukt/voxilian:main ghcr.io/dlukt/voxilian@$DIGEST" ]] ;;
    inspect) printf '{"digest":"%s"}\n' "$RESULT" ;;
    *) exit 1 ;;
esac
STUB
chmod +x "$work/gh" "$work/docker"

# Ignore late completions. Invalid context, malformed inputs and a
# failed lookup must all fail before the registry sees any write.
TIP=2222222222222222222222222222222222222222 bash promote.sh
for bad in GITHUB_REPOSITORY GITHUB_REF GITHUB_EVENT_NAME GITHUB_SHA DIGEST TIP; do
    if env "$bad=invalid" bash promote.sh; then
        echo "accepted bad $bad" >&2
        exit 1
    fi
done
[[ ! -e $LOG ]]
bash promote.sh
[[ $(wc -l <"$LOG") == 2 ]]
if RESULT=wrong bash promote.sh 2>"$work/error"; then
    echo "ignored tag mismatch" >&2
    exit 1
fi
grep -q 'differs from the validated build' "$work/error"
