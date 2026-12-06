package repo

import (
	"bytes"
	"context"
	"errors"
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
// programs (fsmonitor, external diff, textconv) or changing output, and
// that switch off every transport: a partial clone would otherwise fetch
// missing objects from a remote its own config names, with a transport
// command (core.sshCommand) its config sets. GIT_NO_LAZY_FETCH covers that
// only from git 2.44. A -c flag outranks the repository's own
// protocol.<name>.allow.
var hardening = []string{
	"-c", "protocol.allow=never",
	"-c", "protocol.file.allow=never",
	"-c", "protocol.git.allow=never",
	"-c", "protocol.ssh.allow=never",
	"-c", "protocol.http.allow=never",
	"-c", "protocol.https.allow=never",
	"-c", "protocol.ext.allow=never",
	"-c", "core.fsmonitor=false",
	"-c", "core.quotepath=false",
	"-c", "log.showSignature=false",
	"-c", "diff.external=",
	"-c", "color.ui=false",
	"-c", "i18n.logOutputEncoding=UTF-8",
}

// Git runs git in dir with hardened flags and environment and returns
// stdout. Stderr is folded into the error.
//
// The repository's own config is untrusted: it may come with the
// repository (an archive, a shared disk, a CI cache). Besides the flags
// above, every filter driver it defines is switched off for the call, since
// git status runs a driver's clean command on files whose index entry looks
// stale. The overrides go through GIT_CONFIG_COUNT, which, unlike -c, takes
// any driver name literally.
func Git(ctx context.Context, dir string, args ...string) ([]byte, error) {
	return GitInput(ctx, dir, nil, args...)
}

// GitInput is Git with stdin.
func GitInput(ctx context.Context, dir string, stdin []byte, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	env := baseEnv()
	if len(args) > 0 && args[0] != "version" && args[0] != "config" {
		drivers, err := filterDrivers(ctx, dir)
		if err != nil {
			return nil, err
		}
		env = withConfig(env, drivers)
	}
	return run(ctx, dir, env, stdin, args)
}

func baseEnv() []string {
	return append(os.Environ(),
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_NO_LAZY_FETCH=1",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_PAGER=cat",
		"LC_ALL=C",
	)
}

// filterDrivers lists the filter drivers that git config defines for dir,
// from any scope. Reading config runs nothing.
func filterDrivers(ctx context.Context, dir string) ([]string, error) {
	out, err := run(ctx, dir, baseEnv(), nil, []string{"config", "-z", "--get-regexp", `^filter\.`})
	if err != nil {
		var x *exec.ExitError
		if errors.As(err, &x) && x.ExitCode() == 1 {
			return nil, nil // no filter.* keys
		}
		return nil, err
	}
	seen := map[string]bool{}
	var names []string
	for _, entry := range strings.Split(string(out), "\x00") {
		key, _, _ := strings.Cut(entry, "\n")
		i := strings.LastIndexByte(key, '.')
		if !strings.HasPrefix(key, "filter.") || i <= len("filter.") {
			continue
		}
		if name := key[len("filter."):i]; !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	return names, nil
}

// withConfig appends config entries that switch off each filter driver,
// after any GIT_CONFIG_COUNT entries the environment already has.
func withConfig(env []string, drivers []string) []string {
	if len(drivers) == 0 {
		return env
	}
	n, _ := strconv.Atoi(os.Getenv("GIT_CONFIG_COUNT"))
	for _, d := range drivers {
		for _, kv := range [][2]string{{"clean", ""}, {"smudge", ""}, {"process", ""}, {"required", "false"}} {
			env = append(env,
				fmt.Sprintf("GIT_CONFIG_KEY_%d=filter.%s.%s", n, d, kv[0]),
				fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", n, kv[1]))
			n++
		}
	}
	return append(env, fmt.Sprintf("GIT_CONFIG_COUNT=%d", n))
}

func run(ctx context.Context, dir string, env []string, stdin []byte, args []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append(append([]string{}, hardening...), args...)...)
	cmd.Dir = dir
	cmd.Env = env
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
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
var MinGit = [2]int{2, 31} // GIT_CONFIG_COUNT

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
