---
when: Cutting a datacow release, tagging a release, or publishing a version.
extends:
---

# Datacow release

Use this to cut a release. The git tag is the single version source: the binary
version comes from it through `scripts/version.sh` and the Makefile ldflags, and
the tarball name, the Homebrew formula, and the README badge derive from it too.
No file holds a hardcoded current version, so no file is edited to release.

Never hand-run `git tag` and never edit a version number anywhere. Releases go
through `scripts/release.sh` only.

1. Pick the bump. Use `patch` for fixes only, `minor` for features (the current
   pre-1.0 convention), and `major` for breaking changes. For a prerelease, pass
   an explicit version such as `0.3.0-rc1`.
2. Run the gates in [finish.md](finish.md) steps 1-8, 11, and 13 on main, and
   confirm CI is green for HEAD. The script tags the `origin/main` HEAD, so the
   release is exactly the commit CI passed.
3. Run `scripts/release.sh <arg> --dry-run` and read the tag, commit, and state
   it prints. Treat every refusal as a stop. Never bypass a refusal.
4. Run `scripts/release.sh <arg>` with the same argument. It creates and pushes
   the tag only. It makes no commits and changes no other files.
5. Watch the Release workflow run for the tag.
6. Verify the release end to end. Run `gh release view <tag>` and check the
   notes and assets; a stable tag also bumps the Homebrew tap. Verify the
   attestation with the command in [CONTRIBUTING.md](../../CONTRIBUTING.md). For
   a stable release, run `brew upgrade datacow && datacow --version`. For any
   release, check out the fresh tag and run
   `make build VERSION=<version> && ./datacow --version`.
7. If a run fails, follow these rules. Never move or force-push a pushed tag.
   Rerun a failed job for a transient failure such as the tap PAT. Fix forward
   with a new patch tag. If a run crashed after creating the local tag but
   before pushing it, rerun the same command to resume.
