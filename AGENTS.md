# kratos-craft

This repository builds the Go installer. Its embedded layers in `templates/` become standalone projects. Keep the installer and the generated Go backend usable without Node.js.

## Working on the installer

- Read the [glossary](GLOSSARY.md) and relevant [architecture decisions](docs/adr/) before changing behavior.
- Check [current installer options](docs/installer.md) and the [approved project setup design](docs/project-setup.md) separately. The design includes features awaiting implementation.
- Keep wizard, flag and preset answers consistent. Preserve offline rendering, dry runs and existing files during project setup.
- Preserve the [HTTP contract](docs/contract.md) across backend combos. Change generation inputs and regenerate derived files together.
- In generated projects, keep migrations and seeding explicit. Starting the server must never change the schema.

## Verification

- Write feature tests through public entry points. Exercise the built installer, wizard or generated application. Helpers may arrange fixtures and inspect observable outcomes.
- Never use a tautological assertion. Choose the expected outcome independently and identify the regression the test would catch. Optional unit tests only supplement feature coverage. Follow the [test review guide](docs/test-review.md).
- Run `make test-short` for quick feedback and `make test` for installer scenarios and renders. See the [verification plan](docs/implementation.md#verification) for Docker and release checks.

## Project Guide

Keep shared instructions in `AGENTS.md`. The entire contents of `CLAUDE.md` must be the single line `@AGENTS.md`. When generating a Project Guide, tailor it to the selected project and omit these installer maintenance instructions.

## Agent skills

### Issue tracker

Issues and specifications live in GitHub Issues for yhagus/kratos-craft. See `docs/agents/issue-tracker.md`.

### Triage labels

Use the five standard triage labels. See `docs/agents/triage-labels.md`.

### Domain docs

This repository uses a single-context domain model. See `docs/agents/domain.md`.
