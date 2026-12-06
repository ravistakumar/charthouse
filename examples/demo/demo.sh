#!/usr/bin/env bash
# Charthouse demo: from a fresh clone to a cited briefing in a couple of
# minutes. Needs bash, git and Go 1.26+. Run it from the repository root
# with `make demo`, or directly: examples/demo/demo.sh [DIR]
#
# It builds bin/charthouse, creates a small sample monorepo ("acme-shop",
# with a scripted git history) in DIR (default: a new temporary directory),
# and asks Charthouse what an agent should know before changing one file.
# Everything it creates stays in DIR; it writes nothing anywhere else
# except bin/charthouse.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
dir="${1:-$(mktemp -d "${TMPDIR:-/tmp}/charthouse-demo.XXXXXX")}"
mkdir -p "$dir"
dir="$(cd "$dir" && pwd)"
repo="$dir/acme-shop"
bin="$root/bin/charthouse"

if [ -t 1 ]; then bold=$'\033[1m'; dim=$'\033[2m'; off=$'\033[0m'; else bold=; dim=; off=; fi
step() { printf '\n%s== %s%s\n' "$bold" "$1" "$off"; }
note() { printf '%s%s%s\n' "$dim" "$1" "$off"; }
# show prints a command the way you would type it, then runs it inside the
# sample repository. The index goes to the demo folder (--index), so the
# demo leaves nothing in your cache directory.
show() {
	local shown="" a
	for a in "$@"; do
		case "$a" in *" "*) shown+=" \"$a\"" ;; *) shown+=" $a" ;; esac
	done
	printf '%s$ charthouse%s%s\n' "$bold" "$shown" "$off"
	local cmd="$1"
	shift
	(cd "$repo" && "$bin" "$cmd" --index "$dir/index.jsonl" "$@")
}

step "Build"
(cd "$root" && make --no-print-directory build >/dev/null)
"$bin" version

step "Create the sample repository"
rm -rf "$repo"
(cd "$root" && go run ./internal/fixture/mkfixture -out "$repo" >/dev/null)
note "$repo: a monorepo with three services, $(git -C "$repo" rev-list --count HEAD) commits of history, and the"
note "files teams already keep: CODEOWNERS, AGENTS.md and CLAUDE.md, ADRs, a postmortem, manifests."

step "1. What should an agent know before changing refund.ts?"
note "One call, within the default 800-token budget. Every line cites its source, and (!)"
note "marks a rule that no longer matches the repository. --client claude-code leaves out"
note "the rules Claude Code already loads by itself."
show context --client claude-code services/payments/src/refund.ts

step "2. Why do we do it this way?"
show search "idempotency key"

step "3. Who owns it?"
show owners services/payments/src/refund.ts

step "4. Which rules have gone stale?"
show doctor
set +e
(cd "$repo" && "$bin" doctor --strict --index "$dir/index.jsonl" >/dev/null)
code=$?
set -e
note "doctor --strict exits $code when it finds anything, so it can fail a pull request in CI."

step "5. Fix one stale rule; the next call sees it"
note "CONTRIBUTING.md still points at src/legacy/money, which moved to packages/money."
sed 's#src/legacy/money#packages/money#' "$repo/CONTRIBUTING.md" >"$dir/CONTRIBUTING.md.new"
mv "$dir/CONTRIBUTING.md.new" "$repo/CONTRIBUTING.md"
git -C "$repo" -c user.name=demo -c user.email=demo@example.com -c commit.gpgsign=false \
	commit -q -am "docs: point at packages/money"
note "Committed. No re-index step: every command checks whether the repository changed."
show doctor

step "6. The same question over MCP, the way an agent asks it"
note "A whole MCP session piped into 'charthouse mcp' over stdio: handshake, list the tools, one call."
session=$(printf '%s\n' \
	'{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"demo","version":"0"}}}' \
	'{"jsonrpc":"2.0","method":"notifications/initialized"}' \
	'{"jsonrpc":"2.0","id":2,"method":"tools/list"}' \
	'{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"charthouse_search","arguments":{"query":"what happened in INC-482","limit":2}}}')
replies=$(cd "$repo" && printf '%s\n' "$session" | "$bin" mcp --index "$dir/index.jsonl" 2>/dev/null)
printf '%s$ charthouse mcp%s   %s(3 requests in, 3 replies out)%s\n' "$bold" "$off" "$dim" "$off"
printf 'tools: %s\n' "$(printf '%s\n' "$replies" | grep -o '"name":"charthouse_[a-z]*"' | cut -d'"' -f4 | paste -sd' ' -)"
printf 'charthouse_search result:\n'
printf '%s\n' "$replies" | grep '"id":3' | sed -e 's/.*"text":"//' -e 's/"}\].*//' -e 's/\\n/\n/g' -e 's/\\"/"/g' | sed '/^$/d'

step "Done"
note "The sample repository is in $repo; try your own questions there, for example:"
note "  cd $repo && $bin context --index $dir/index.jsonl services/checkout/src/cart.ts"
note "To use Charthouse on your own repository: README.md, then docs/usage.md."
