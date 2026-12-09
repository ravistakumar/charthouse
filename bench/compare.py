#!/usr/bin/env python3
"""Compare benchmark rounds: totals per group of tasks, and rule by rule.

    python3 bench/compare.py runs runs-r2 > bench/results/round2/compare.md

Each argument is a directory of runs under $BENCH_DIR (default
$TMPDIR/bench). It reads the transcripts there, which are not published:
"In the briefing" counts the with-arm runs in which a Charthouse result
cited the rule's source line.

The interval is a bootstrap over tasks (rules within a task are not
independent): 4,000 resamples, fixed seed, 2.5th and 97.5th percentiles of
the with-minus-without difference in the share of rules followed.
"""

import json
import os
import random
import re
import statistics
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
BENCH = os.environ.get("BENCH_DIR") or os.path.join(os.environ.get("TMPDIR", "/tmp"), "bench")
ROUND1 = ("ocm", "otel")


def load_tasks():
    tasks = {}
    for name in sorted(os.listdir(os.path.join(HERE, "tasks"))):
        if name.endswith(".json"):
            with open(os.path.join(HERE, "tasks", name)) as f:
                for t in json.load(f):
                    tasks[t["id"]] = t
    return tasks


def load_runs(d):
    out = []
    for rid in sorted(os.listdir(d)):
        p = os.path.join(d, rid)
        if os.path.exists(os.path.join(p, "done")):
            with open(os.path.join(p, "meta.json")) as f:
                m = json.load(f)
            m["dir"] = p
            out.append(m)
    return out


def briefing_text(run_dir):
    """The text of every Charthouse tool result in a transcript."""
    ids, texts = set(), []
    with open(os.path.join(run_dir, "transcript.jsonl")) as f:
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
    for path, line in re.findall(r"([\w./-]+):(\d+)", source):
        n = int(line)
        for m in re.finditer(re.escape(path) + r":(\d+)(?:-(\d+))?", text):
            if int(m.group(1)) <= n <= int(m.group(2) or m.group(1)):
                return True
    return False


def group(tid):
    repo = tid.split("-")[0]
    return "sample" if repo == "acme" else ("round 1 tasks" if repo in ROUND1 else "new tasks")


def rate(runs):
    ok = sum(sum(m["score"]["rules"].values()) for m in runs)
    return ok, sum(len(m["score"]["rules"]) for m in runs)


def interval(runs):
    tids = sorted({m["task"] for m in runs if m["score"]["rules"]})
    if not tids:
        return None

    def diff(ts):
        sel = [m for t in ts for m in runs if m["task"] == t]
        (a, n), (b, k) = rate([m for m in sel if m["arm"] == "with"]), rate([m for m in sel if m["arm"] == "without"])
        return a / n - b / k

    rng = random.Random(1)
    ds = sorted(diff([rng.choice(tids) for _ in tids]) for _ in range(4000))
    return diff(tids), ds[100], ds[3899]


def summary(runs, w):
    w("| Tasks | Arm | Rules followed | Task done | Called Charthouse | Median input tokens | Median turns | Median seconds |")
    w("|---|---|---|---|---|---|---|---|")
    groups = ["round 1 tasks", "new tasks", "real repositories", "sample"]
    for g in groups:
        sel = [m for m in runs if group(m["task"]) == g or (g == "real repositories" and group(m["task"]) != "sample")]
        if not sel:
            continue
        for arm in ("without", "with"):
            rs = [m for m in sel if m["arm"] == arm]
            ok, n = rate(rs)
            called = sum(m["score"]["charthouse_calls"] > 0 for m in rs)
            w(f"| {g} | {arm} | {ok}/{n} ({100 * ok / max(n, 1):.0f}%) | "
              f"{sum(m['score']['verify'] for m in rs)}/{len(rs)} | "
              f"{f'{called}/{len(rs)}' if arm == 'with' else ''} | "
              f"{statistics.median(m['score']['input_tokens'] for m in rs):,.0f} | "
              f"{statistics.median(m['score']['turns'] for m in rs):g} | "
              f"{statistics.median(m['seconds'] for m in rs):.0f} |")
    w("")
    for g in groups:
        sel = [m for m in runs if group(m["task"]) == g or (g == "real repositories" and group(m["task"]) != "sample")]
        iv = interval(sel) if sel else None
        if iv:
            d, lo, hi = iv
            w(f"- {g}: with minus without {100 * d:+.1f} points, 95% interval over tasks [{100 * lo:+.1f}, {100 * hi:+.1f}]")
    w("")


def per_rule(runs, tasks, w):
    w("| Task | Rule | Indexed | In the briefing | without | with |")
    w("|---|---|---|---|---|---|")
    for tid in sorted(tasks):
        wo = [m for m in runs if m["task"] == tid and m["arm"] == "without"]
        wi = [m for m in runs if m["task"] == tid and m["arm"] == "with"]
        if not wo:
            continue
        texts = [briefing_text(m["dir"]) for m in wi]
        for r in tasks[tid]["rules"]:
            cited = sum(cites(t, r["source"]) for t in texts)
            w(f"| {tid} | {r['id']} | {'yes' if r.get('indexed') else 'no'} | {cited}/{len(wi)} | "
              f"{sum(m['score']['rules'][r['id']] for m in wo)}/{len(wo)} | "
              f"{sum(m['score']['rules'][r['id']] for m in wi)}/{len(wi)} |")
    w("")


def main():
    tasks = load_tasks()
    lines = []
    w = lines.append
    for name in sys.argv[1:]:
        runs = [m for m in load_runs(os.path.join(BENCH, name)) if m["task"] in tasks]
        w(f"## {name} ({len(runs)} runs)")
        w("")
        summary(runs, w)
        per_rule(runs, tasks, w)
    print("\n".join(lines))


if __name__ == "__main__":
    main()
