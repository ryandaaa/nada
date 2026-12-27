#!/usr/bin/env bash
# Runs only in the restricted publish job after packages have been validated.
set -euo pipefail
: "${VERSION:?}" "${ASSEMBLED:?}" "${EXPECTED_COMMIT:?}" "${GITHUB_REPOSITORY:?}"
[[ "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
[[ "$(cat packaging/release-version.txt)" == "$VERSION" ]]
[[ "$EXPECTED_COMMIT" =~ ^[0-9a-f]{40}$ ]]
tag="v$VERSION"

# All eleven expected release assets must exist, exactly once, in their
# associated immutable job's archive. Never publish arbitrary extras.
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/assets" "$work/downloaded"
assets="$work/assets"
copy_exact() {
    local kind=$1
    shift
    for filename in "$@"; do
        [[ -f "$ASSEMBLED/$kind/$filename" && ! -L "$ASSEMBLED/$kind/$filename" && -s "$ASSEMBLED/$kind/$filename" ]]
        cp -- "$ASSEMBLED/$kind/$filename" "$assets/$filename"
    done
    [[ $(find "$ASSEMBLED/$kind" -maxdepth 1 -type f | wc -l) -eq $# ]]
}
copy_exact linux-amd64 "nada_${VERSION}_amd64.deb" "nada-${VERSION}-1.x86_64.rpm" "Nada-${VERSION}-x86_64.AppImage" "nada-${VERSION}-linux-amd64.tar.gz"
copy_exact linux-arm64 "nada_${VERSION}_arm64.deb" "nada-${VERSION}-1.aarch64.rpm" "Nada-${VERSION}-aarch64.AppImage" "nada-${VERSION}-linux-arm64.tar.gz"
copy_exact windows-amd64 "nada_${VERSION}_windows_amd64.zip"
copy_exact macos-amd64 "nada_${VERSION}_macos_amd64.zip"
copy_exact macos-arm64 "nada_${VERSION}_macos_arm64.zip"
(cd "$assets"; LC_ALL=C sha256sum -- * > "$work/SHA256SUMS.txt"; mv "$work/SHA256SUMS.txt" .)
[[ $(find "$assets" -maxdepth 1 -type f | wc -l) -eq 12 ]]

# Releases are gated on the existing source workflow for this exact commit,
# not on a previous green run. Poll with a fixed deadline; a red run fails.
source_ok=false
for _ in $(seq 1 60); do
    runs=$(gh run list --repo "$GITHUB_REPOSITORY" --workflow source-ci.yml --commit "$EXPECTED_COMMIT" --json status,conclusion,databaseId --limit 10)
    if jq -e 'any(.[]; .status == "completed" and .conclusion == "success")' <<<"$runs" >/dev/null; then
        source_ok=true
        break
    fi
    if jq -e 'length > 0 and all(.[]; .status == "completed")' <<<"$runs" >/dev/null; then
        echo "Source checks did not succeed for $EXPECTED_COMMIT."
        exit 1
    fi
    sleep 10
done
[[ "$source_ok" == true ]] || { echo "Source checks timed out."; exit 1; }
[[ "$(gh api "repos/$GITHUB_REPOSITORY/git/ref/heads/main" --jq .object.sha)" == "$EXPECTED_COMMIT" ]] || { echo "main moved; refusing stale publication."; exit 1; }

# Never replace a published release or an unrelated tag. A failed upload
# may be resumed only against the exact same draft commit and identical
# already-uploaded bytes. No asset is clobbered.
if existing=$(gh release view "$tag" --repo "$GITHUB_REPOSITORY" --json isDraft,tagName,targetCommitish,assets 2>/dev/null); then
    jq -e --arg version "$tag" --arg commit "$EXPECTED_COMMIT" '.isDraft and .tagName==$version and .targetCommitish==$commit' <<<"$existing" >/dev/null || { echo "Existing release is not our matching draft."; exit 1; }
    mapfile -t existing_names < <(jq -r '.assets[].name' <<<"$existing")
    if (( ${#existing_names[@]} )); then
        mkdir "$work/existing"
        gh release download "$tag" --repo "$GITHUB_REPOSITORY" --pattern '*' --dir "$work/existing"
        for name in "${existing_names[@]}"; do
            [[ "$name" == "$(basename "$name")" && -f "$assets/$name" ]]
            cmp "$assets/$name" "$work/existing/$name"
        done
    fi
    missing=()
    for f in "$assets"/*; do
        if [[ ! -f "$work/existing/$(basename "$f")" ]]; then missing+=("$f"); fi
    done
    if (( ${#missing[@]} )); then
        gh release upload "$tag" --repo "$GITHUB_REPOSITORY" "${missing[@]}"
    fi
else
    if existing=$(gh api "repos/$GITHUB_REPOSITORY/git/ref/tags/$tag" --jq .object.sha 2>/dev/null); then
        [[ "$existing" == "$EXPECTED_COMMIT" ]] || { echo "Unrelated existing tag."; exit 1; }
    fi
    gh release create "$tag" --repo "$GITHUB_REPOSITORY" --target "$EXPECTED_COMMIT" --title "Nada $VERSION" --notes-file packaging/release-notes.md --draft "$assets"/*
fi
release=$(gh release view "$tag" --repo "$GITHUB_REPOSITORY" --json isDraft,tagName,targetCommitish,assets)
jq -e --arg version "$tag" --arg commit "$EXPECTED_COMMIT" '.isDraft and .tagName==$version and .targetCommitish==$commit and (.assets|length)==12' <<<"$release" >/dev/null
# Fetch the private draft's actual uploaded bytes back and compare every
# SHA256 before turning the draft into the public download.
gh release download "$tag" --repo "$GITHUB_REPOSITORY" --pattern '*' --dir "$work/downloaded"
cmp "$assets/SHA256SUMS.txt" "$work/downloaded/SHA256SUMS.txt"
(cd "$work/downloaded"; sha256sum -c SHA256SUMS.txt)
[[ $(find "$work/downloaded" -maxdepth 1 -type f | wc -l) -eq 12 ]]
gh release edit "$tag" --repo "$GITHUB_REPOSITORY" --draft=false --latest
[[ "$(gh api "repos/$GITHUB_REPOSITORY/git/ref/tags/$tag" --jq .object.sha)" == "$EXPECTED_COMMIT" ]]
gh release view "$tag" --repo "$GITHUB_REPOSITORY" --json isDraft,url,assets
