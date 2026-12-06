package fixture

import "time"

// step is one commit in the acme-shop history. Files under the step's
// number in acme.txtar are written first, then moves and removals applied.
type step struct {
	date    time.Time
	msg     string
	moves   [][2]string
	removes []string
	// revertOf names the step whose commit this one reverts; the message
	// gets git's standard "This reverts commit <sha>." body.
	revertOf int
}

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 12, 0, 0, 0, time.UTC) }

var steps = []step{
	1:  {date: day(2025, 1, 6), msg: "Initial commit"},
	2:  {date: day(2025, 1, 20), msg: "Start recording architecture decisions"},
	3:  {date: day(2025, 2, 3), msg: "Add payments service"},
	4:  {date: day(2025, 3, 2), msg: "ADR-0007: idempotency keys on every payment mutation"},
	5:  {date: day(2025, 4, 14), msg: "Add checkout service"},
	6:  {date: day(2025, 5, 5), msg: "payments: add refunds"},
	7:  {date: day(2025, 6, 2), msg: "Move money helpers to packages/money", moves: [][2]string{{"src/legacy/money/money.ts", "packages/money/money.ts"}}},
	8:  {date: day(2025, 6, 16), msg: "ADR-0005: money as integer cents"},
	9:  {date: day(2025, 7, 7), msg: "Remove legacy billing", removes: []string{"services/legacy-billing"}},
	10: {date: day(2025, 8, 4), msg: "payments: refund reasons"},
	11: {date: day(2025, 9, 1), msg: "payments: partial refunds"},
	12: {date: day(2025, 10, 6), msg: "payments: charge attempts"},
	13: {date: day(2025, 11, 3), msg: "Switch refunds to async queue"},
	14: {date: day(2025, 11, 5), revertOf: 13},
	15: {date: day(2026, 1, 12), msg: "payments: write refunds to the ledger"},
	16: {date: day(2026, 2, 11), msg: "Fix double refunds (INC-482)\n\nCheck the idempotency key before writing to the ledger."},
	17: {date: day(2026, 2, 20), msg: "Postmortem for INC-482"},
	18: {date: day(2026, 3, 9), msg: "Add admin API"},
	19: {date: day(2026, 4, 6), msg: "Add API client, style guide, agent rules and ownership"},
	20: {date: day(2026, 6, 1), msg: "payments: disputes"},
}
