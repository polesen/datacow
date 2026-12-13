# Ask for the password when no source has one

- **Shipped:** 2026-12-12
- **PR:** [#82](https://github.com/polesen/datacow/pull/82)

> **TL;DR** — When every source is empty and there is a terminal, datacow asks
> once with no echo. With no terminal it fails immediately, listing the sources
> it tried. The prompt works before the TUI starts and as a modal from inside it.

## Outcome

A datasource with no stored credential still connects in one keystroke at the
terminal, and never hangs a script.

## Why

`ReadPassword` fails fast on a pipe, and `/dev/tty` is unavailable without a
controlling terminal. Both are desirable. The in-app case needed a supported
path: `tea.Suspend` stops the process with SIGTSTP rather than handing back the
terminal, so the modal is the correct mechanism.

## What shipped

- "No credential found" is distinguished from "credential wrong". Only the first
  prompts; a rejected password is an error, not an invitation to retype.
- First connection prompts before `tea.NewProgram` starts, on `/dev/tty`, so a
  redirected stdin still prompts and a no-TTY run exits with an error.
- In multi-datasource mode the prompt is an in-app modal with a masked field,
  and the screen is restored unchanged afterwards.
- `--no-ask` disables the prompt for every datasource.
- The prompt shows the datasource name and user, never the password, and the
  value lives in memory only.

## Verification

Acceptance tests cover the pty prompt, the piped-stdin failure with the source
list in under a second, the in-app modal, and `--no-ask`. The rendered screen
never contains the typed characters.
