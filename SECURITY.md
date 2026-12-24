# Security policy

Firebreak runs privileged operations on Fire TV devices (`adb`, package removal, optional temporary root through an upstream exploit). We take reports about the tool's own safety seriously.

## Supported versions

| Version | Supported |
|---|---|
| 0.1.x | ✅ |
| older | ❌ |

## Reporting a vulnerability

**Do not open a public issue.** Use GitHub's private vulnerability reporting: go to the repository's **Security** tab → **Report a vulnerability**, or email the maintainer listed on the GitHub profile.

Please include:

- the Firebreak version (`firebreak version`) and OS you ran it from;
- the command line (with LAN IPs removed) and the relevant output;
- what went wrong and the impact you see (for example: a package could be removed despite `core_keep`; a device not matching the profile was modified; a script injection through profile data; secrets leaked into a snapshot or log).

You can expect an acknowledgement within a few days. Please give us a reasonable window to ship a fix before publishing.

## Scope

In scope:

- bypassing profile validation or device matching (`core_keep` conflicts, protected mismatch, bad package/component names);
- command injection into on-device scripts, or unsafe `su -c` quoting;
- changes made to a device without `--yes`, or to a device the profile does not match;
- downgrade/preloader paths being invoked by `firebreak root`;
- sensitive data from the device ending up somewhere other than the local snapshot/backup directory you asked for.

Out of scope:

- vulnerabilities in `adb`, GhostLock, tvOS Launcher, Beeb, F-Droid, Aurora Store, SmartTube, Nuvio, Tailscale, or Fire OS itself — report those upstream;
- device damage or data loss caused by deliberately running commands outside Firebreak's safety rails;
- the fact that de-Amazoning may void warranties or breach terms of service (documented and accepted).

## How Firebreak reduces risk

- Dry-run by default; `--yes` is required for every change.
- Profiles are validated on every load; `remove` and `core_keep` must be disjoint.
- `apply` refuses to run when the device does not match the profile's model, codename, build, API and fingerprint.
- Package and component names are regex-validated before they enter any generated device script.
- Snapshots and backups are written with `0600`/`0700` permissions locally and are listed in `.gitignore`.
- No telemetry, no analytics, no network access except downloading profile app URLs you asked for.
- No exploit binaries are bundled; `root` orchestrates a GhostLock checkout you built and only runs `root.sh`.
