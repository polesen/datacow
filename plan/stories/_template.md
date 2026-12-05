# <Title — the user-visible outcome, not the implementation>

- **slug:** `<slug>` · **branch:** `story/<slug>` · **depends on:** `<slug>` (merged) | none
- **size:** S | M (an L means split it before starting) — a judgement about whether
  this fits **one session**
- **touches:** core | tui | api | web | infra | docs

> **TL;DR** — Three or four sentences for the owner: what this gives a user, and
> the one or two things worth knowing before reading the rest. Plain language, no
> file paths.

## Outcome

One sentence, from the user's point of view. If you cannot write it in one
sentence, the story is not sliced yet.

## Why

Two or three sentences of intent, so judgement calls in the grey areas land the
right way. This is the section that lets an agent decide something the spec forgot.

## In scope

- ...

## Out of scope / What NOT to change

- ... Anything a reasonable agent would otherwise add. This prevents scope creep
  more reliably than review does.

## Acceptance criteria

- Observable outcome, not an implementation detail.
- ...

## Definition of Done

Run [`.agents/playbooks/finish.md`](../../.agents/playbooks/finish.md), then pstack's
Opening a PR playbook.
