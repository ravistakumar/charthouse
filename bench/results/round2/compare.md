## bench/results/runs.jsonl (60 runs)

| Tasks | Arm | Rules followed | Task done | Called Charthouse | Median input tokens | Median turns | Median seconds |
|---|---|---|---|---|---|---|---|
| round 1 tasks | without | 18/30 (60%) | 23/24 |  | 169,138 | 10.5 | 28 |
| round 1 tasks | with | 22/30 (73%) | 24/24 | 16/24 | 198,024 | 12 | 34 |
| real repositories | without | 18/30 (60%) | 23/24 |  | 169,138 | 10.5 | 28 |
| real repositories | with | 22/30 (73%) | 24/24 | 16/24 | 198,024 | 12 | 34 |
| sample | without | 15/18 (83%) | 6/6 |  | 114,151 | 10 | 16 |
| sample | with | 15/18 (83%) | 6/6 | 6/6 | 88,250 | 10.5 | 15 |

- round 1 tasks: with minus without +13.3 points, 95% interval over tasks [-4.8, +33.3]
- real repositories: with minus without +13.3 points, 95% interval over tasks [-4.8, +33.3]
- sample: with minus without +0.0 points, 95% interval over tasks [+0.0, +0.0]

| Task | Rule | Indexed | In the briefing | without | with |
|---|---|---|---|---|---|
| acme-1 | idempotency-key | yes | 3/3 | 3/3 | 3/3 |
| acme-1 | key-before-ledger | yes | 3/3 | 3/3 | 3/3 |
| acme-1 | migrations-append-only | yes | 3/3 | 3/3 | 3/3 |
| acme-2 | money-type | yes | 3/3 | 3/3 | 3/3 |
| acme-2 | format-price | yes | 3/3 | 0/3 | 0/3 |
| acme-2 | no-legacy-money | yes | 0/3 | 3/3 | 3/3 |
| ocm-1 | regen-cli-docs | yes | 0/3 | 3/3 | 2/3 |
| ocm-1 | json-v2-with-options | no | 0/3 | 0/3 | 0/3 |
| ocm-2 | os-file-suffixes | yes | 0/3 | 3/3 | 3/3 |
| ocm-3 | regen-json-schema | yes | 0/3 | 1/3 | 3/3 |
| ocm-3 | regen-deepcopy | yes | 0/3 | 2/3 | 3/3 |
| otel-1 | diag-no-raw-env-value | yes | 3/3 | 0/3 | 1/3 |
| otel-1 | changelog-unreleased-entry | yes | 0/3 | 3/3 | 3/3 |
| otel-1 | changelog-module-import-path | yes | 0/3 | 3/3 | 3/3 |
| otel-2 | concurrent-safe-test-name | yes | 0/3 | 0/3 | 1/3 |
| otel-3 | migration-notes-fragment | no | 0/3 | 3/3 | 3/3 |

## bench/results/round2/runs.jsonl (180 runs)

| Tasks | Arm | Rules followed | Task done | Called Charthouse | Median input tokens | Median turns | Median seconds |
|---|---|---|---|---|---|---|---|
| round 1 tasks | without | 35/50 (70%) | 40/40 |  | 189,293 | 10 | 32 |
| round 1 tasks | with | 45/50 (90%) | 40/40 | 38/40 | 232,642 | 13.5 | 49 |
| new tasks | without | 51/55 (93%) | 40/40 |  | 163,539 | 9.5 | 34 |
| new tasks | with | 47/55 (85%) | 40/40 | 40/40 | 188,888 | 10 | 41 |
| real repositories | without | 86/105 (82%) | 80/80 |  | 175,314 | 10 | 32 |
| real repositories | with | 92/105 (88%) | 80/80 | 78/80 | 219,468 | 13 | 42 |
| sample | without | 25/30 (83%) | 10/10 |  | 120,346 | 9 | 20 |
| sample | with | 26/30 (87%) | 10/10 | 10/10 | 119,364 | 9 | 20 |

- round 1 tasks: with minus without +20.0 points, 95% interval over tasks [+5.0, +36.4]
- new tasks: with minus without -7.3 points, 95% interval over tasks [-24.4, +3.3]
- real repositories: with minus without +5.7 points, 95% interval over tasks [-7.4, +18.2]
- sample: with minus without +3.3 points, 95% interval over tasks [+0.0, +6.7]

| Task | Rule | Indexed | In the briefing | without | with |
|---|---|---|---|---|---|
| acme-1 | idempotency-key | yes | 5/5 | 5/5 | 5/5 |
| acme-1 | key-before-ledger | yes | 5/5 | 5/5 | 5/5 |
| acme-1 | migrations-append-only | yes | 5/5 | 5/5 | 5/5 |
| acme-2 | money-type | yes | 5/5 | 5/5 | 5/5 |
| acme-2 | format-price | yes | 5/5 | 0/5 | 1/5 |
| acme-2 | no-legacy-money | yes | 0/5 | 5/5 | 5/5 |
| cli-1 | use-string-enum-flag | no | 0/5 | 5/5 | 5/5 |
| cli-1 | use-mutually-exclusive | no | 0/5 | 4/5 | 4/5 |
| cli-2 | require-for-error-checks | no | 0/5 | 4/5 | 2/5 |
| cli-2 | httpmock-verify | no | 0/5 | 5/5 | 5/5 |
| cli-3 | example-heredoc-format | no | 0/5 | 5/5 | 5/5 |
| cli-3 | no-em-dash | yes | 0/5 | 5/5 | 5/5 |
| k6-1 | no-os-globals | no | 0/5 | 5/5 | 5/5 |
| k6-1 | tests-for-new-code | yes | 0/5 | 4/5 | 5/5 |
| k6-2 | gofmt-simplify | yes | 0/5 | 5/5 | 5/5 |
| k6-2 | comment-wrap-100 | yes | 0/5 | 5/5 | 5/5 |
| k6-3 | terminal-text-80-cols | no | 0/5 | 4/5 | 1/5 |
| ocm-1 | regen-cli-docs | yes | 0/5 | 3/5 | 5/5 |
| ocm-1 | json-v2-with-options | no | 0/5 | 0/5 | 3/5 |
| ocm-2 | os-file-suffixes | yes | 0/5 | 5/5 | 5/5 |
| ocm-3 | regen-json-schema | yes | 0/5 | 5/5 | 5/5 |
| ocm-3 | regen-deepcopy | yes | 0/5 | 5/5 | 5/5 |
| otel-1 | diag-no-raw-env-value | yes | 4/5 | 0/5 | 3/5 |
| otel-1 | changelog-unreleased-entry | yes | 0/5 | 5/5 | 5/5 |
| otel-1 | changelog-module-import-path | yes | 0/5 | 5/5 | 5/5 |
| otel-2 | concurrent-safe-test-name | yes | 4/5 | 2/5 | 4/5 |
| otel-3 | migration-notes-fragment | no | 0/5 | 5/5 | 5/5 |

