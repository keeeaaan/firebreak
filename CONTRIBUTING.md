# Contributing to Firebreak

Thanks for wanting to help. Firebreak removes system software from other people's Sticks, so the bar for changes is simple: **small, reviewable, safe by default, and tested**.

## Ground rules

- **Be decent.** Harassment, piracy talk, and "just disable the check" patches are not welcome.
- **No exploit binaries, Amazon APKs or firmware in PRs.** Firebreak wraps tools like GhostLock; it doesn't ship them.
- **No secrets or personal data in commits.** That includes LAN IPs, device serials, MAC addresses, account names, work app APKs, and backup snapshots. Use `192.168.1.50` style placeholders in docs and tests.
- **Safety rails aren't up for trade.** A PR that lets `apply` run on an unmatched device, drops the `--yes` requirement, lets `remove` overlap `core_keep`, or skips the flush wait needs a very good reason and a live device to prove it on. Usually it's a no.

## Development

Requirements: Go 1.22+ (CI uses the version in `go.mod`), `adb` for live tests. No Node or external Go dependencies.

```sh
make build       # ./bin/firebreak
make test        # unit tests, no device needed
make vet
make fmt-check
make live-test FIREBREAK_TEST_SERIAL=192.168.1.50:5555   # opt-in, read-only verification against a Stick
```

CI runs `gofmt -l .`, `go vet ./...`, `go test ./...` and a build on Linux, macOS and Windows.

## What to change where

| Change | Where |
|---|---|
| New build support / package lists / settings | `internal/profile/profiles/<id>.json` (+ tests if counts change) |
| Command or flag | `internal/cli/cli.go`, plus `usageText` and `cmdHelp` in the same file, README, and docs |
| Phase logic | `internal/engine/*.go` with unit tests where the logic is pure |
| adb interaction | `internal/adb/adb.go` (keep it dependency-free) |
| Hub app | `apps/tv-settings-hub/`, then rebuild `internal/bundled/tv-settings-hub.apk` and keep both in sync |
| Landing page | `site/` (assets come from `assets/`) |

## Adding a profile

1. Run `firebreak scan -s <serial> -o stock.json` on the target build.
2. Copy the closest embedded profile and adjust `id`, `name`, `match`, `expect`, package lists and apps.
3. Validate: `firebreak plan -s <serial> --profile-file path.json` (read-only).
4. Only if you have a device you can restore, run `firebreak apply ... --profile-file path.json --yes` and `firebreak verify ... --profile-file path.json`.
5. Add the profile under `internal/profile/profiles/`, update the embedded-profile test, README and CHANGELOG.

## Pull requests

- One topic per PR; explain **why**, what you tested (unit and, if applicable, live device model/build), and any behaviour change.
- Update docs alongside code.
- Run `make fmt-check test vet` before pushing.
- By contributing you agree your work is licensed under the MIT licence.

## Reporting security issues

Please follow [SECURITY.md](SECURITY.md) instead of opening a public issue for anything that could put a user's device or data at risk.
