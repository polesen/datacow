# Stories

A story is a self-contained brief for one agent session. One story = one branch =
one PR.

## Lifecycle

```
plan/stories/<slug>.md  →  shipped by a PR whose last commit moves it to
                           docs/history/<NNNN-slug>.md + one HISTORY.md line
```

- **Write** a story from [`_template.md`](_template.md). Keep it inside one session.
- **Start** it with pstack's poteto-mode:

  ```bash
  ./scripts/run-task.sh plan/stories/<slug>.md
  ```

  OpenCode is the default driver. `--claude` uses Claude Code. `--worktree` starts
  the driver in a fresh git worktree. `--model` and `--effort` pass through.
- **Finish** with [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md),
  then pstack's Opening a PR playbook. Let pstack choose the PR body and flow.
- **Ship** — in the shipping PR's last commit, move the story to
  `docs/history/<NNNN-slug>.md` (Shipped/PR header) and append one line to
  `docs/HISTORY.md`. Nothing runs after merge to do this for you.

## Writing a story

Use [`_template.md`](_template.md). A good story has:

- the user-visible outcome in one sentence;
- enough intent for judgement calls the spec forgot;
- explicit in-scope and out-of-scope lists;
- acceptance criteria that are observable;
- a **What NOT to change** section.

## Scoping rules

- One story = one branch = one PR.
- A story should fit one autonomous agent session (a few hours).
- If it depends on another story's output, park it in `plan/later/` until that ships.
- "What NOT to change" is mandatory — it forces explicit scope decisions before
  the agent starts.
