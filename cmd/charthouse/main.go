// Command charthouse indexes a git repository's conventions, decisions,
// ownership, dependencies and incidents, and serves them to coding agents.
//
// Exit codes: 0 ok, 1 runtime failure, 2 usage error or refused bind,
// 3 findings (doctor --strict). Results go to stdout, logs to stderr.
package main

import (
	"os"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
