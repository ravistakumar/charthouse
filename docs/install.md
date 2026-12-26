# Install

> **v0.1.0 is not published yet.** Until it is, install with Go or from a
> clone. The prebuilt binaries and the MCP Bundle arrive with
> that release.

Charthouse is one static binary. It needs **git 2.31 or later** at run time,
and nothing else.

**With Go 1.26 or later:**

```bash
go install github.com/ravistakumar/charthouse/cmd/charthouse@latest
```

This puts `charthouse` in `$(go env GOPATH)/bin`.

**From a clone:** `make build` writes `./bin/charthouse`; copy it onto your
`PATH`.

Put the binary somewhere that lasts beyond this shell: agents launch it
later with their own `PATH`.

## After the v0.1.0 release

These steps work only once the release is out.

**Prebuilt binary** (Linux and macOS, amd64 and arm64), from the
[releases page](https://github.com/ravistakumar/charthouse/releases):

```bash
VERSION=0.1.0
OS=$(uname -s | tr '[:upper:]' '[:lower:]')                 # linux or darwin
ARCH=$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')  # amd64 or arm64
NAME=charthouse_${VERSION}_${OS}_${ARCH}
BASE=https://github.com/ravistakumar/charthouse/releases/download/v$VERSION
curl -fsSLO "$BASE/$NAME.tar.gz"
curl -fsSL "$BASE/checksums.txt" | grep " $NAME.tar.gz\$" | shasum -a 256 -c
tar -xzf "$NAME.tar.gz"
sudo install "$NAME/charthouse" /usr/local/bin/charthouse   # or any directory on your PATH
charthouse version
```

Each release also has a build provenance attestation:
`gh attestation verify "$NAME.tar.gz" --repo ravistakumar/charthouse`.
The macOS binaries are not signed or notarized; downloaded with `curl` as
above they run as they are, but one downloaded with a browser is blocked by
Gatekeeper until you run `xattr -d com.apple.quarantine` on it.
