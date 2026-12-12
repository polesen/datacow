# Ask for the password when no source has one

- **slug:** `password-prompt` · **branch:** `story/password-prompt` · **depends on:** `credential-sources` (merged)
- **size:** S (one session)
- **touches:** core, tui, docs

> **TL;DR** — When every credential source comes up empty and there is a terminal,
> ask once with no echo. When there is no terminal, fail immediately with a message
> that names the sources that were tried. The prompt must work both before the TUI
> starts and when a second datasource connects from inside the running TUI.

## Outcome

A datasource with no stored credential still connects in one keystroke at the
terminal, and never hangs a script.

## Why

Measured in [credential handling](../../docs/design/credential-handling.md), spike 8.
`ReadPassword` fails fast on a pipe, and `/dev/tty` is unavailable without a
controlling terminal. Both are desirable. Bubble Tea v2.2.0 ships
`tea.Suspend`/`SuspendMsg` and `ExecProcess`, so the in-TUI case has a supported
path rather than a hack.

## In scope

- Detect "no credential found" distinctly from "credential wrong". Only the first
  prompts.
- `--no-ask` on the root command disables the prompt for every datasource. With the
  flag set, a missing credential is the same fail-fast error as a run with no
  terminal.
- First connection: prompt before `tea.NewProgram` starts, on `/dev/tty`, so a
  redirected stdin still prompts and a no-TTY run exits with an error.
- Lazy connection in multi-datasource mode: an in-app modal with a masked text
  field. `tea.Suspend` was the plan, but it stops the process with SIGTSTP rather
  than handing the terminal back, so the modal is the supported path.
- The prompt shows the datasource name and user, never the password, and disables
  echo for the duration of the read.
- The entered password lives in memory for the life of the process and is not
  written anywhere.
- A non-TTY failure message lists `password_env`, `password_file`, the keychain,
  the helper, and the vendor ambient sources, neutral sources first.
- A no-credential failure on any path names the neutral sources first and the
  vendor files second, in one list.

## Out of scope / What NOT to change

- No "remember this password" and no keychain write.
- No password prompt for SQLite.
- Do not prompt on a wrong password. A rejected credential is an error, not an
  invitation to type it again.
- Do not add a `--password` flag.

## Acceptance criteria

- With every source empty and a pty attached, datacow prompts, hides what is typed,
  and connects on Enter.
- The same run with stdin a pipe and no controlling terminal exits non-zero with a
  message naming the sources that were tried, in under a second.
- In multi-datasource mode, selecting an entry without a credential prompts, and
  the screen is restored unchanged after the prompt.
- The prompt text and the rendered screen never contain the typed characters.
- `datacow --no-ask` on a datasource with no credential exits non-zero immediately
  with the source list, even on a pty.

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
