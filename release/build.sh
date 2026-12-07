#!/bin/sh
# Builds the release files for one tag into an empty output directory:
#
#   release/build.sh v0.1.0 dist
#
# writes, for linux and darwin on amd64 and arm64,
#   charthouse_<version>_<os>_<arch>.tar.gz   the binary, LICENSE and README.md
# and
#   charthouse-<version>.mcpb                 MCP Bundle with all four binaries
#   server.json                               MCP Registry entry, with the bundle's SHA-256
#   checksums.txt                             SHA-256 of every file above
#
# .github/workflows/release.yml runs it; it runs the same on a laptop, and
# publishes nothing. Needs go, tar, zip and jq.
set -eu

tag=${1:?usage: release/build.sh vX.Y.Z OUTDIR}
out=${2:?usage: release/build.sh vX.Y.Z OUTDIR}
case "$tag" in
v[0-9]*.[0-9]*.[0-9]*) ;;
*) echo "build.sh: tag $tag is not vMAJOR.MINOR.PATCH" >&2; exit 2 ;;
esac
version=${tag#v}
root=$(cd "$(dirname "$0")/.." && pwd)
mkdir -p "$out"
out=$(cd "$out" && pwd)
if [ -n "$(ls -A "$out")" ]; then
	echo "build.sh: $out is not empty" >&2
	exit 2
fi

# The committed server.json names the version it is for; it must match the tag.
want="https://github.com/ravistakumar/charthouse/releases/download/$tag/charthouse-$version.mcpb"
if [ "$(jq -r .version "$root/server.json")" != "$version" ] ||
	[ "$(jq -r '.packages[0].version' "$root/server.json")" != "$version" ] ||
	[ "$(jq -r '.packages[0].identifier' "$root/server.json")" != "$want" ]; then
	echo "build.sh: server.json is not for $tag; set its version and identifier first" >&2
	exit 1
fi

# Archive entries owned by root, not by whoever ran the build.
owner=
if tar --version 2>/dev/null | grep -q GNU; then owner="--owner=0 --group=0 --numeric-owner"; else owner="--uid 0 --gid 0 --uname root --gname root"; fi

sha256() { if command -v sha256sum >/dev/null; then sha256sum "$@"; else shasum -a 256 "$@"; fi; }

export CGO_ENABLED=0
export COPYFILE_DISABLE=1 # no macOS metadata files in the archives
work=$(mktemp -d "${TMPDIR:-/tmp}/charthouse-release.XXXXXX")
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/mcpb/server"

for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64; do
	os=${target%/*}
	arch=${target#*/}
	name="charthouse_${version}_${os}_${arch}"
	mkdir -p "$work/$name"
	(cd "$root" && GOOS=$os GOARCH=$arch go build -trimpath \
		-ldflags "-s -w -X github.com/ravistakumar/charthouse/internal/version.Version=$tag" \
		-o "$work/$name/charthouse" ./cmd/charthouse)
	cp "$root/LICENSE" "$root/README.md" "$work/$name/"
	tar $owner -C "$work" -czf "$out/$name.tar.gz" "$name"
	cp "$work/$name/charthouse" "$work/mcpb/server/charthouse-$os-$arch"
done

# The bundle: manifest, a launcher that picks the binary, the four binaries.
jq --arg v "$version" '.version = $v' "$root/release/mcpb/manifest.json" >"$work/mcpb/manifest.json"
cp "$root/release/mcpb/charthouse" "$work/mcpb/server/charthouse"
chmod 755 "$work/mcpb/server/"*
cp "$root/LICENSE" "$root/README.md" "$work/mcpb/"
bundle="charthouse-$version.mcpb"
(cd "$work/mcpb" && zip -q -X -r "$out/$bundle" manifest.json server LICENSE README.md)

# The registry entry, with the bundle's hash filled in.
sum=$(sha256 "$out/$bundle" | cut -d' ' -f1)
jq --arg sum "$sum" '.packages[0].fileSha256 = $sum' "$root/server.json" >"$out/server.json"

(cd "$out" && sha256 ./*.tar.gz ./*.mcpb server.json | sed 's| \./| |' >checksums.txt)
echo "build.sh: wrote $out"
ls -l "$out"
