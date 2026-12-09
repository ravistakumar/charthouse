#!/usr/bin/env python3
"""With/without benchmark for Charthouse: the same coding agent does the same
task twice, once with Charthouse's MCP server and once without, and each
change is checked against rules the repository has written down.

Standard library only. Subcommands:

  bench.py prepare            clone the benchmark repositories at their pinned commits
  bench.py run [--reps N] [--tasks a,b] [--jobs J]
                              run every task x arm x repetition not yet run
  bench.py score              (re)score every finished run
  bench.py report             print the results table (markdown)

Work happens under $BENCH_DIR (default $TMPDIR/bench). Nothing is written
into this repository except by `report --write`.
"""

import argparse
import concurrent.futures
import hashlib
import json
import os
import random
import re
import shutil
import subprocess
import sys
import time

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
BENCH = os.environ.get("BENCH_DIR") or os.path.join(os.environ.get("TMPDIR", "/tmp"), "bench")
# Agents see their working directory, so it is kept free of words like
# "bench" or the arm's name.
WORKSPACE = os.environ.get("BENCH_WORKSPACE") or os.path.join(os.environ.get("TMPDIR", "/tmp"), "ws")
CHARTHOUSE = os.environ.get("CHARTHOUSE_BIN") or os.path.join(ROOT, "bin", "charthouse")
ARMS = ("without", "with")
# Each round of runs keeps its own runs and results, so a later round never
# overwrites an earlier one: round 1 is runs/ and results/, round N is
# runs-rN/ and results/roundN/.
ROUND = int(os.environ.get("BENCH_ROUND") or 1)
RUNS = os.path.join(BENCH, "runs" if ROUND == 1 else f"runs-r{ROUND}")
RESULTS = os.path.join(HERE, "results") if ROUND == 1 else os.path.join(HERE, "results", f"round{ROUND}")

# Tools that have nothing to do with a coding task, or that reach outside the
# run (the network, other sessions, scheduling). Removed from both arms.
DISALLOWED = [
    "WebSearch", "WebFetch", "SendMessage", "ListAgents", "Workflow",
    "CronCreate", "CronDelete", "CronList", "RemoteTrigger", "PushNotification",
    "DesignSync", "ScheduleWakeup", "Artifact", "ArtifactComments", "ArtifactData",
    "Monitor", "EnterWorktree", "ExitWorktree",
]

# The agent works in a repository whose text is untrusted, and it needs a
# shell: an allowlist of commands changed the outcome in the pilot (a refused
# `cat > file <<EOF` left one arm's change unwritten while the agent reported
# it done). So the shell is not restricted here, and isolation has to come
# from outside: the harness refuses to start unless the caller says it runs
# inside a sandbox (BENCH_SANDBOXED=1). The published runs used Claude Code's
# sandbox, with writes confined to $TMPDIR and network egress filtered. What
# is restricted is the same in both arms: the tools in DISALLOWED and the
# flags below that make go or git run another program.
ALLOWED = ["Read", "Edit", "Write", "MultiEdit", "Glob", "Grep", "LS", "TodoWrite", "Bash"]
DENIED_FLAGS = [
    "Bash(go:*-toolexec*)", "Bash(git:*--ext-diff*)", "Bash(git:*--textconv*)",
]

REPOS = {
    "acme": {"fixture": True},
    "open-component-model": {"url": "https://github.com/open-component-model/open-component-model"},
    "opentelemetry-go": {"url": "https://github.com/open-telemetry/opentelemetry-go"},
    "cli": {"url": "https://github.com/cli/cli"},
    "k6": {"url": "https://github.com/grafana/k6"},
}


def sh(cmd, cwd=None, env=None, timeout=None, check=True):
    r = subprocess.run(cmd, cwd=cwd, env=env, timeout=timeout, shell=isinstance(cmd, str),
                       stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
    if check and r.returncode != 0:
        raise RuntimeError(f"{cmd!r} failed ({r.returncode}):\n{r.stdout[-2000:]}")
    return r


def load_tasks():
    tasks = []
    for name in sorted(os.listdir(os.path.join(HERE, "tasks"))):
        if name.endswith(".json"):
            with open(os.path.join(HERE, "tasks", name)) as f:
                tasks.extend(json.load(f))
    return tasks


def go_env(_work):
    # A scrubbed environment: no tokens or keys from the caller's shell. HOME
    # stays so that `claude` finds its sign-in.
    keep = {"PATH", "HOME", "USER", "LOGNAME", "LANG", "TMPDIR", "TERM", "SHELL",
            "SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS", "REQUESTS_CA_BUNDLE"}
    env = {k: v for k, v in os.environ.items()
           if k in keep or k.lower() in ("http_proxy", "https_proxy", "all_proxy", "no_proxy")}
    env.update({
        "GOMODCACHE": os.path.join(BENCH, "gomod"),
        "GOCACHE": os.path.join(BENCH, "gocache"),
        "GOFLAGS": "-mod=mod",
        "GOPROXY": "off",
        "GOTOOLCHAIN": "auto",
    })
    return env


def cmd_prepare(_):
    os.makedirs(os.path.join(BENCH, "repos"), exist_ok=True)
    for name, spec in REPOS.items():
        dest = os.path.join(BENCH, "repos", name)
        if os.path.isdir(dest):
            continue
        if spec.get("fixture"):
            env = dict(os.environ, GOCACHE=os.path.join(ROOT, ".cache", "go-build"),
                       GOMODCACHE=os.path.join(ROOT, ".cache", "mod"))
            sh(["go", "run", "./internal/fixture/mkfixture", "-out", dest], cwd=ROOT, env=env)
        else:
            sh(["git", "clone", "-q", spec["url"], dest])
    print("repos ready under", os.path.join(BENCH, "repos"))


def run_id(task, arm, rep):
    return f"{task['id']}.{arm}.{rep}"


def neutral_dir(rid):
    # The agent sees its working directory: it must not say which arm it is in.
    h = hashlib.sha256(rid.encode()).hexdigest()[:10]
    return os.path.join(WORKSPACE, h)


def remove_work(work):
    # Deletes one run's workspace and nothing else: only a direct child of
    # WORKSPACE named the way neutral_dir names it. Point BENCH_WORKSPACE at a
    # scratch directory that holds nothing but these.
    parent, name = os.path.split(os.path.normpath(work))
    if parent != os.path.normpath(WORKSPACE) or not re.fullmatch(r"[0-9a-f]{10}", name):
        raise SystemExit(f"refusing to delete {work}: not a run workspace under {WORKSPACE}")
    shutil.rmtree(work, ignore_errors=True)


def prepare_run(task, arm, rep):
    rid = run_id(task, arm, rep)
    work = neutral_dir(rid)
    repo = os.path.join(work, task["repo"])
    if os.path.isdir(work):
        remove_work(work)
    os.makedirs(work)
    sh(["git", "clone", "-q", "--no-local", os.path.join(BENCH, "repos", task["repo"]), repo])
    sh(["git", "checkout", "-q", "--detach", task["commit"]], cwd=repo)
    sh(["git", "remote", "remove", "origin"], cwd=repo)
    return work, repo


def mcp_config(arm, work):
    servers = {}
    if arm == "with":
        servers["charthouse"] = {
            "command": CHARTHOUSE,
            "args": ["mcp", "--client", "claude-code"],
            # Charthouse keeps its index cache under the user cache dir.
            "env": {"HOME": os.path.join(BENCH, "chhome")},
        }
    path = os.path.join(BENCH, "mcp", hashlib.sha256(work.encode()).hexdigest()[:10] + ".json")
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w") as f:
        json.dump({"mcpServers": servers}, f)
    return path


def do_run(task, arm, rep, model, timeout):
    rid = run_id(task, arm, rep)
    out_dir = os.path.join(RUNS, rid)
    if os.path.exists(os.path.join(out_dir, "done")):
        return rid, "skipped"
    os.makedirs(out_dir, exist_ok=True)
    work, repo = prepare_run(task, arm, rep)
    if arm == "with":
        # Warm the index the way a configured user would have it.
        sh([CHARTHOUSE, "index", "--repo", repo], env=dict(os.environ, HOME=os.path.join(BENCH, "chhome")))
    cfg = mcp_config(arm, work)
    allowed = list(ALLOWED) + (["mcp__charthouse"] if arm == "with" else [])
    cmd = ["claude", "-p", task["prompt"], "--output-format", "stream-json", "--verbose",
           "--setting-sources", "project", "--strict-mcp-config", "--mcp-config", cfg,
           "--no-session-persistence", "--permission-mode", "default",
           "--allowedTools", *allowed, "--disallowedTools", *DISALLOWED, *DENIED_FLAGS]
    if model:
        cmd += ["--model", model]
    start = time.time()
    with open(os.path.join(out_dir, "transcript.jsonl"), "w") as f:
        try:
            p = subprocess.run(cmd, cwd=repo, env=go_env(work), stdin=subprocess.DEVNULL, stdout=f,
                               stderr=subprocess.STDOUT,
                               timeout=timeout, text=True)
            code = p.returncode
        except subprocess.TimeoutExpired:
            code = "timeout"
    meta = {"run": rid, "task": task["id"], "arm": arm, "rep": rep, "model": model or "default",
            "exit": code, "seconds": round(time.time() - start, 1), "work": work}
    with open(os.path.join(out_dir, "meta.json"), "w") as f:
        json.dump(meta, f, indent=1)
    meta = score_run(task, out_dir)
    # The run is scored and its change saved as a patch (score_run rebuilds
    # the workspace from it to rescore): free the disk.
    remove_work(meta["work"])
    if meta["score"]["api_error"]:
        # The API failing (a connection error, a usage limit) says nothing
        # about either arm: the run is left to be retried. A timeout counts.
        return rid, f"not counted: {meta['score']['api_error']}"
    open(os.path.join(out_dir, "done"), "w").close()
    return rid, code


def parse_transcript(path):
    """Usage, turns and tool calls from a stream-json transcript."""
    calls, result = [], None
    with open(path) as f:
        for line in f:
            try:
                ev = json.loads(line)
            except ValueError:
                continue
            if ev.get("type") == "assistant":
                for c in ev.get("message", {}).get("content", []):
                    if c.get("type") == "tool_use":
                        calls.append(c.get("name", ""))
            elif ev.get("type") == "result":
                result = ev
    edits = [i for i, n in enumerate(calls) if n in ("Edit", "Write", "MultiEdit", "NotebookEdit")]
    ch = [i for i, n in enumerate(calls) if n.startswith("mcp__charthouse__")]
    u = (result or {}).get("usage", {})
    return {
        "tool_calls": len(calls),
        "charthouse_calls": len(ch),
        "charthouse_before_first_edit": bool(ch) and (not edits or ch[0] < edits[0]),
        "turns": (result or {}).get("num_turns"),
        "input_tokens": u.get("input_tokens", 0) + u.get("cache_creation_input_tokens", 0)
        + u.get("cache_read_input_tokens", 0),
        "output_tokens": u.get("output_tokens", 0),
        "cost_usd_list": (result or {}).get("total_cost_usd"),
        "is_error": (result or {}).get("is_error", result is None),
        "api_error": (result or {}).get("api_error"),
    }


# The agent could have changed the clone's .git/config. Every git call made
# while scoring (ours and the rule checks') overrides the settings that run a
# program, and ignores system and global config.
SAFE_GIT = {"core.hooksPath": "/dev/null", "core.fsmonitor": "false",
            "core.pager": "cat", "core.sshCommand": "false", "protocol.allow": "never"}


def scoring_env(work):
    env = go_env(work)
    env.update({"GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": "/dev/null",
                "GIT_CONFIG_COUNT": str(len(SAFE_GIT)), "GIT_PAGER": "cat"})
    for i, (k, v) in enumerate(SAFE_GIT.items()):
        env[f"GIT_CONFIG_KEY_{i}"] = k
        env[f"GIT_CONFIG_VALUE_{i}"] = v
    return env


def write_hidden(repo, path, content):
    """Write a hidden test file inside repo, never through a symlink."""
    root = os.path.realpath(repo)
    full = os.path.join(root, path)
    parent = os.path.realpath(os.path.dirname(full))
    if os.path.commonpath([root, parent]) != root:
        raise RuntimeError(f"hidden file {path} resolves outside the repository")
    os.makedirs(parent, exist_ok=True)
    target = os.path.join(parent, os.path.basename(full))
    if os.path.lexists(target):
        os.unlink(target)
    fd = os.open(target, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o644)
    with os.fdopen(fd, "w") as f:
        f.write(content)
    return target


_pristine = {}


def restore_git_config(task, repo):
    """Put back the .git/config the harness made, whatever the agent did to it
    (diff drivers and the like cannot all be overridden from outside: an
    empty diff.external makes git diff fail), and remove the files that would
    point git elsewhere. Refuses a .git that is a symlink or a gitfile."""
    key = task["repo"]
    if key not in _pristine:
        tmp = os.path.join(BENCH, "pristine", key)
        if not os.path.isdir(tmp):
            os.makedirs(os.path.dirname(tmp), exist_ok=True)
            sh(["git", "clone", "-q", "--no-local", "--no-checkout", os.path.join(BENCH, "repos", key), tmp])
            sh(["git", "remote", "remove", "origin"], cwd=tmp)
        with open(os.path.join(tmp, ".git", "config")) as f:
            _pristine[key] = f.read()
    root = os.path.realpath(repo)
    gitdir = os.path.join(root, ".git")
    if os.path.islink(gitdir) or not os.path.isdir(gitdir):
        raise RuntimeError(f"{repo}: .git is not a plain directory; not scoring it")
    for sub in ("info", "objects/info"):
        if os.path.islink(os.path.join(gitdir, sub)):
            raise RuntimeError(f"{repo}: .git/{sub} is a symlink; not scoring it")
    # Files that make git read config or objects from elsewhere.
    for name in ("config", "commondir", "config.worktree", "info/attributes", "objects/info/alternates"):
        path = os.path.join(gitdir, name)
        if os.path.lexists(path):
            os.unlink(path)
    fd = os.open(os.path.join(gitdir, "config"), os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o644)
    with os.fdopen(fd, "w") as f:
        f.write(_pristine[key])


def restore_work(task, meta, out_dir):
    """Rebuild a deleted workspace from the base commit and the saved patch."""
    work, repo = prepare_run(task, meta["arm"], meta["rep"])
    patch = os.path.join(out_dir, "change.patch")
    if os.path.getsize(patch):
        sh(["git", "-c", "core.hooksPath=/dev/null", "apply", "--binary", "--whitespace=nowarn", patch], cwd=repo)
    return work


def score_run(task, out_dir):
    with open(os.path.join(out_dir, "meta.json")) as f:
        meta = json.load(f)
    if not os.path.isdir(meta["work"]) and os.path.exists(os.path.join(out_dir, "change.patch")):
        meta["work"] = restore_work(task, meta, out_dir)
    repo = os.path.join(meta["work"], task["repo"])
    restore_git_config(task, repo)
    env = scoring_env(meta["work"])
    env["BASE"] = task["commit"]
    sh(["git", "add", "-A", "-N"], cwd=repo, env=env, check=False)
    rules = {}
    for r in task.get("rules", []):
        p = sh(["bash", "-c", r["check"]], cwd=repo, env=env, check=False, timeout=600)
        rules[r["id"]] = p.returncode == 0
    written = [write_hidden(repo, path, content) for path, content in task.get("hidden_files", {}).items()]
    verify = True
    if task.get("verify"):
        p = sh(["bash", "-c", task["verify"]], cwd=repo, env=env, check=False, timeout=1200)
        verify = p.returncode == 0
        with open(os.path.join(out_dir, "verify.log"), "w") as f:
            f.write(p.stdout[-20000:])
    for target in written:
        os.unlink(target)
    git_diff = ["git", "diff", "--no-ext-diff", "--no-textconv", task["commit"]]
    diff = sh(git_diff + ["--stat"], cwd=repo, env=env, check=False).stdout
    with open(os.path.join(out_dir, "change.diff"), "w") as f:
        subprocess.run(git_diff, cwd=repo, env=env, stdout=f, stderr=subprocess.DEVNULL)
    with open(os.path.join(out_dir, "change.patch"), "w") as f:
        subprocess.run(git_diff + ["--binary"], cwd=repo, env=env, stdout=f, stderr=subprocess.DEVNULL)
    score = {"rules": rules, "verify": verify, "diffstat": diff.strip().splitlines()[-1:] if diff.strip() else []}
    score.update(parse_transcript(os.path.join(out_dir, "transcript.jsonl")))
    meta["score"] = score
    with open(os.path.join(out_dir, "meta.json"), "w") as f:
        json.dump(meta, f, indent=1)
    return meta


def require_sandbox():
    if os.environ.get("BENCH_SANDBOXED") != "1":
        sys.exit("bench.py runs an agent, and code from other repositories and agent-written changes: run it "
                 "inside a sandbox (no network but the model API, writes confined to $TMPDIR) and set "
                 "BENCH_SANDBOXED=1")


def cmd_run(a):
    require_sandbox()
    tasks = load_tasks()
    if a.tasks:
        keep = set(a.tasks.split(","))
        tasks = [t for t in tasks if t["id"] in keep]
    jobs = []
    for rep in range(1, a.reps + 1):
        for t in tasks:
            arms = list(ARMS)
            random.Random(f"{t['id']}.{rep}").shuffle(arms)
            for arm in arms:
                jobs.append((t, arm, rep))
    with concurrent.futures.ThreadPoolExecutor(max_workers=a.jobs) as ex:
        futs = [ex.submit(do_run, t, arm, rep, a.model, a.timeout) for t, arm, rep in jobs]
        for fut in concurrent.futures.as_completed(futs):
            try:
                rid, code = fut.result()
                print(f"{time.strftime('%H:%M:%S')} {rid}: {code}", flush=True)
            except Exception as e:  # keep going; the run is retried next time
                print(f"{time.strftime('%H:%M:%S')} error: {e}", flush=True)


def finished_runs():
    base = RUNS
    out = []
    for rid in sorted(os.listdir(base)) if os.path.isdir(base) else []:
        p = os.path.join(base, rid)
        if os.path.exists(os.path.join(p, "done")):
            with open(os.path.join(p, "meta.json")) as f:
                out.append(json.load(f))
    return out


def cmd_score(_):
    require_sandbox()
    tasks = {t["id"]: t for t in load_tasks()}
    for m in finished_runs():
        meta = score_run(tasks[m["task"]], os.path.join(RUNS, m["run"]))
        remove_work(meta["work"])
    print("rescored")


def cmd_report(a):
    tasks = {t["id"]: t for t in load_tasks()}
    runs = [m for m in finished_runs() if m["task"] in tasks]
    lines = []
    w = lines.append
    w("| task | arm | runs | rules followed | task verified | Charthouse called | before first edit | tokens in (median) | turns (median) | minutes (median) |")
    w("|---|---|---|---|---|---|---|---|---|---|")

    def med(xs):
        xs = sorted(x for x in xs if x is not None)
        return xs[len(xs) // 2] if xs else None

    totals = {arm: [0, 0, 0, 0] for arm in ARMS}  # rules ok, rules, verified, runs
    for tid in sorted(tasks):
        for arm in ARMS:
            rs = [m for m in runs if m["task"] == tid and m["arm"] == arm]
            if not rs:
                continue
            ok = sum(sum(m["score"]["rules"].values()) for m in rs)
            n = sum(len(m["score"]["rules"]) for m in rs)
            ver = sum(m["score"]["verify"] for m in rs)
            called = sum(m["score"]["charthouse_calls"] > 0 for m in rs)
            early = sum(m["score"]["charthouse_before_first_edit"] for m in rs)
            t = totals[arm]
            t[0] += ok; t[1] += n; t[2] += ver; t[3] += len(rs)
            w(f"| {tid} | {arm} | {len(rs)} | {ok}/{n} | {ver}/{len(rs)} | "
              f"{called if arm == 'with' else '-'} | {early if arm == 'with' else '-'} | "
              f"{med([m['score']['input_tokens'] for m in rs]):,} | {med([m['score']['turns'] for m in rs])} | "
              f"{med([m['seconds'] for m in rs]) / 60:.1f} |")
    w("")
    for arm in ARMS:
        ok, n, ver, r = totals[arm]
        if r:
            w(f"- **{arm}**: rules followed {ok}/{n} ({100 * ok / max(n, 1):.0f}%), task verified {ver}/{r}")
    text = "\n".join(lines)
    print(text)
    if a.write:
        rows = [public_row(m, tasks[m["task"]]) for m in runs]
        os.makedirs(RESULTS, exist_ok=True)
        with open(os.path.join(RESULTS, "runs.jsonl"), "w") as f:
            for r in rows:
                f.write(json.dumps(r, sort_keys=True) + "\n")
        with open(os.path.join(RESULTS, "table.md"), "w") as f:
            f.write(text + "\n")


# The fields of a run that are published in results/*/runs.jsonl. Anything
# else in meta.json (the workspace path, an API error message) stays local.
PUBLIC_META = ("run", "task", "arm", "rep", "model", "seconds", "exit")
PUBLIC_SCORE = ("rules", "verify", "diffstat", "tool_calls", "turns", "input_tokens", "output_tokens",
                "cost_usd_list", "charthouse_calls", "charthouse_before_first_edit")


def public_row(m, task):
    row = {k: m[k] for k in PUBLIC_META}
    row.update({k: m["score"].get(k) for k in PUBLIC_SCORE})
    # Whether a Charthouse result in the transcript cited each rule's source
    # line: computed here because transcripts are not published.
    text = briefing_text(os.path.join(RUNS, m["run"], "transcript.jsonl"))
    row["rules_cited"] = {r["id"]: cites(text, r["source"]) for r in task.get("rules", [])}
    return row


def briefing_text(path):
    """The text of every Charthouse tool result in a stream-json transcript."""
    ids, texts = set(), []
    with open(path) as f:
        for line in f:
            try:
                ev = json.loads(line)
            except ValueError:
                continue
            msg = ev.get("message") if isinstance(ev, dict) else None
            content = msg.get("content", []) if isinstance(msg, dict) else []
            for c in content if isinstance(content, list) else []:
                if not isinstance(c, dict):
                    continue
                if c.get("type") == "tool_use" and c.get("name", "").startswith("mcp__charthouse"):
                    ids.add(c.get("id"))
                elif c.get("type") == "tool_result" and c.get("tool_use_id") in ids:
                    body = c.get("content")
                    if isinstance(body, list):
                        body = "".join(x.get("text", "") for x in body if isinstance(x, dict))
                    texts.append(body or "")
    return "\n".join(texts)


def cites(text, source):
    """Whether text cites a line named in source ("path:line", several allowed)."""
    for p, line in re.findall(r"([\w./-]+):(\d+)", source):
        n = int(line)
        for m in re.finditer(re.escape(p) + r":(\d+)(?:-(\d+))?", text):
            if int(m.group(1)) <= n <= int(m.group(2) or m.group(1)):
                return True
    return False


def main():
    ap = argparse.ArgumentParser()
    sub = ap.add_subparsers(dest="cmd", required=True)
    sub.add_parser("prepare")
    r = sub.add_parser("run")
    r.add_argument("--reps", type=int, default=1)
    r.add_argument("--tasks")
    r.add_argument("--jobs", type=int, default=2)
    r.add_argument("--model")
    r.add_argument("--timeout", type=int, default=1800)
    sub.add_parser("score")
    rp = sub.add_parser("report")
    rp.add_argument("--write", action="store_true")
    a = ap.parse_args()
    {"prepare": cmd_prepare, "run": cmd_run, "score": cmd_score, "report": cmd_report}[a.cmd](a)


if __name__ == "__main__":
    main()
