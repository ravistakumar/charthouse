package repo

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Timeout bounds every git invocation.
var Timeout = 30 * time.Second

// hardening are flags that stop repository or user config from running
// programs (fsmonitor, external diff, textconv) or changing output.
var hardening = []string{
	"-c", "core.fsmonitor=false",
	"-c", "core.quotepath=false",
	"-c", "log.showSignature=false",
	"-c", "diff.external=",
	"-c", "color.ui=false",
	"-c", "i18n.logOutputEncoding=UTF-8",
}

// Git runs git in dir with hardened flags and environment and returns
// stdout. Stderr is folded into the error.
func Git(ctx context.Context, dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append(append([]string{}, hardening...), args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_NO_LAZY_FETCH=1",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_PAGER=cat",
		"LC_ALL=C",
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if ctx.Err() != nil {
			msg = "timed out"
		}
		return stdout.Bytes(), fmt.Errorf("git %s: %w: %s", args[0], err, msg)
	}
	return stdout.Bytes(), nil
}

// MinGit is the oldest git version Charthouse supports.
var MinGit = [2]int{2, 30}

func checkVersion(ctx context.Context, dir string) error {
	out, err := Git(ctx, dir, "version")
	if err != nil {
		return err
	}
	// "git version 2.54.0 (Apple Git-157)"
	f := strings.Fields(string(out))
	if len(f) < 3 {
		return fmt.Errorf("git: cannot read version %q", out)
	}
	parts := strings.SplitN(f[2], ".", 3)
	if len(parts) < 2 {
		return fmt.Errorf("git: cannot read version %q", out)
	}
	major, _ := strconv.Atoi(parts[0])
	minor, _ := strconv.Atoi(parts[1])
	if major < MinGit[0] || major == MinGit[0] && minor < MinGit[1] {
		return fmt.Errorf("git %s is too old; Charthouse needs %d.%d or newer", f[2], MinGit[0], MinGit[1])
	}
	return nil
}
