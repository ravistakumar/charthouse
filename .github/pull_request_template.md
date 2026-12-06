## What changes for users

<!-- One or two sentences: what someone running Charthouse will notice. "Nothing" is a fine answer for refactors. -->

## Why

<!-- Link the issue (Fixes #…) or explain the problem. -->

## Checklist

- [ ] `make check` passes locally.
- [ ] New behaviour has a test; a new check has a look-alike test that must not fire.
- [ ] Goldens changed only where the output really changed, and the diff is in this PR.
- [ ] Docs (`README.md`, `docs/`) updated if a command, flag, source or format changed.
- [ ] If an extractor's output changed, its `Version()` was bumped.
- [ ] If a coding agent wrote part of this, I have read and tested all of it myself.
