# Reviewing tests

A test earns its place by failing when behavior breaks. Apply this review to the installer's tests and to the suites under `templates/`. The generated README carries a shorter version for project owners.

## Name the regression

State the plausible change that would turn the test red, for example "the summary omits a flag given in a preset". If you cannot name one, the test protects nothing. To confirm, break that behavior, watch the test fail for the expected reason, then restore it.

## Trace the expected value

Take each expected value from a source other than the code under test: the [HTTP contract](contract.md), the specification, a worked example or a literal written by hand.

A value derived from production code carries that code's mistakes. If a test expects the pipeline file that the installer's own selection function returns, a bug in that function changes both sides and the test still passes. Write `.gitlab-ci.yml` instead. Look for these forms:

- calling the function under test, or one it uses, to build the expected value
- repeating the implementation's calculation in the test
- copying actual output into a golden file without checking it against the requirement
- asserting what a fixture or fake was set up to return

Production lists may supply the inputs to cover, such as every offered combo. Pin their expected size or content independently, as `appComboCount` does.

## What CI checks

`make tests-check`, part of `make check`, rejects assertions the source alone proves meaningless: a value compared with itself, a condition that is always true or false, and `len(x) < 0`. It skips anything uncertain, such as comparing the results of two calls. Fullstack projects apply the same check to their browser specs, where it also rejects an `expect` that involves only literals.

It reads syntax only. It cannot tell whether an expected value is correct, where it came from or whether the test reaches the behavior it names. A green check therefore does not replace this review.
