#!/usr/bin/env bash
# Called only by the serialized, trusted main-branch promotion job.
set -euo pipefail

image=ghcr.io/dlukt/voxilian
[[ $GITHUB_REPOSITORY == dlukt/voxilian && $GITHUB_REF == refs/heads/main && $GITHUB_EVENT_NAME == push ]]
[[ $GITHUB_SHA =~ ^[0-9a-f]{40}$ && $DIGEST =~ ^sha256:[0-9a-f]{64}$ ]]
revision=$(gh api "repos/$GITHUB_REPOSITORY/git/ref/heads/main" --jq .object.sha)
[[ $revision =~ ^[0-9a-f]{40}$ ]]
if [[ $revision != "$GITHUB_SHA" ]]; then
    echo "Main advanced. Retaining $GITHUB_SHA at $DIGEST without moving the branch tag."
    exit 0
fi

docker buildx imagetools create --tag "$image:main" "$image@$DIGEST"
published=$(docker buildx imagetools inspect "$image:main" --format '{{json .Manifest}}' | jq -er .digest)
if [[ $published != "$DIGEST" ]]; then
    echo "Published index differs from the validated build" >&2
    exit 1
fi
echo "Published $GITHUB_SHA at $DIGEST"
