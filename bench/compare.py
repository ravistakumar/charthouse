#!/usr/bin/env python3
"""Compare benchmark rounds: totals per group of tasks, and rule by rule.

    python3 bench/compare.py bench/results/runs.jsonl bench/results/round2/runs.jsonl \
        > bench/results/round2/compare.md

Each argument is a published runs.jsonl (written by `bench.py report
--write`), so this needs nothing outside the repository. "In the briefing"
counts the with-arm runs whose Charthouse results cited the rule's source
line (`rules_cited`, worked out from the transcript by the report step).

The interval is a bootstrap over tasks (rules within a task are not
independent): 4,000 resamples, fixed seed, 2.5th and 97.5th percentiles of
the with-minus-without difference in the share of rules followed.
"""

import json
import os
import random
import statistics
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
ROUND1 = ("ocm", "otel")
GROUPS = ("round 1 tasks", "new tasks", "real repositories", "sample")


def load_tasks():
    tasks = {}
    for name in sorted(os.listdir(os.path.join(HERE, "tasks"))):
        if name.endswith(".json"):
            with open(os.path.join(HERE, "tasks", name)) as f:
                for t in json.load(f):
                    tasks[t["id"]] = t
    return tasks


def load_runs(path):
    with open(path) as f:
        return [json.loads(line) for line in f if line.strip()]


def group(tid):
    repo = tid.split("-")[0]
    return "sample" if repo == "acme" else ("round 1 tasks" if repo in ROUND1 else "new tasks")


def in_group(m, g):
    return group(m["task"]) == g or (g == "real repositories" and group(m["task"]) != "sample")


def rate(runs):
    return sum(sum(m["rules"].values()) for m in runs), sum(len(m["rules"]) for m in runs)


def interval(runs):
    tids = sorted({m["task"] for m in runs if m["rules"]})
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
    for g in GROUPS:
        sel = [m for m in runs if in_group(m, g)]
        for arm in ("without", "with") if sel else ():
            rs = [m for m in sel if m["arm"] == arm]
            ok, n = rate(rs)
            called = sum(m["charthouse_calls"] > 0 for m in rs)
            w(f"| {g} | {arm} | {ok}/{n} ({100 * ok / max(n, 1):.0f}%) | "
              f"{sum(m['verify'] for m in rs)}/{len(rs)} | "
              f"{f'{called}/{len(rs)}' if arm == 'with' else ''} | "
              f"{statistics.median(m['input_tokens'] for m in rs):,.0f} | "
              f"{statistics.median(m['turns'] for m in rs):g} | "
              f"{statistics.median(m['seconds'] for m in rs):.0f} |")
    w("")
    for g in GROUPS:
        iv = interval([m for m in runs if in_group(m, g)])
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
        for r in tasks[tid]["rules"]:
            cited = sum(m["rules_cited"][r["id"]] for m in wi)
            w(f"| {tid} | {r['id']} | {'yes' if r.get('indexed') else 'no'} | {cited}/{len(wi)} | "
              f"{sum(m['rules'][r['id']] for m in wo)}/{len(wo)} | "
              f"{sum(m['rules'][r['id']] for m in wi)}/{len(wi)} |")
    w("")


def main():
    tasks = load_tasks()
    lines = []
    w = lines.append
    for path in sys.argv[1:]:
        runs = [m for m in load_runs(path) if m["task"] in tasks]
        w(f"## {os.path.relpath(path, os.path.dirname(HERE))} ({len(runs)} runs)")
        w("")
        summary(runs, w)
        per_rule(runs, tasks, w)
    print("\n".join(lines))


if __name__ == "__main__":
    main()
