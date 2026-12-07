# Bubble Tea, Lip Gloss and Bubbles v2 Migration

This file is the former `plan/later/lipgloss-v2-upgrade.md` draft, updated with
the outcome after [#71](https://github.com/polesen/datacow/pull/71). The original
draft is kept below: two of its assumptions were wrong, and the correction is the
useful part of the record. It also absorbs the former
`plan/later/teatest-dependency-pin.md`, which the same migration resolved.

## Outcome

`charm.land/bubbletea/v2` v2.2.0, `charm.land/lipgloss/v2` v2.1.1,
`charm.land/bubbles/v2` v2.2.2 and `x/exp/teatest/v2` moved together. Bubbles
v2's guide requires all three.

What the draft promised and did not happen: `Style.BorderTitle` does not exist
in Lip Gloss v2 (checked the whole v2.1.1 module tree, `borders.go`, `set.go`
and main's README), so `renderPanel()`'s manual title splice stays.

What actually changed:

- **Style is a pure value.** `AdaptiveColor` is gone, so the light/dark choice
  became a runtime decision. It lives in `style.Theme`, owned by `App` and
  injected into each view; `tea.BackgroundColorMsg` re-applies it in place.
- **Declarative view.** `App.View()` returns `tea.View`, and `AltScreen` and
  `WindowTitle` are declared per frame instead of as program options.
- **Key model.** `KeyMsg` → `KeyPressMsg`, `Type` → `Code`, `Runes` → `Text`.
- **Always truecolor.** v1 emitted nothing without a TTY; tests now assert on
  `style.Plain(view)`.
- **Diff renderer.** App integration tests wait on the rendered screen through
  `internal/tui/frames`, because the v2 renderer splits text across cursor
  moves. `TestE2E_SmokeFlow` drives the real binary on a pty and writes frames
  to `.tmp/frames/`; the `expect` script and its tool requirement are gone.

The `teatest` pseudo-version draft is also resolved: the tests run on
`x/exp/teatest/v2`, which still has no tagged release, so Dependabot keeps the
same guard on the new module path.

Known leftovers: the light-background palette has no reviewed frame, and
`charm.land/cvt` requires a newer `ultraviolet` than bubbletea does. MVS selects
it and the frame tests exercise the renderer against it; the note in `go.mod`
records when to revisit.

## Original draft

### Motivation

Lipgloss v2 adds native `BorderTitle` support and a cleaner adaptive-color API.
These would eliminate two workarounds that are currently baked into datacow:

1. **Manual border-title construction** — `renderPanel()` in `internal/tui/app.go` builds
   the top border line by hand (splicing title text between corner char and dashes) because
   v1 has no `BorderTitle` API. v2 makes this a one-liner on the style.
2. **`AdaptiveColor` struct** — v1's background detection is unreliable on some terminals.
   v2 replaces the struct with an explicit `LightDark(hasDark)` function that takes real I/O.

### What v2 Adds (relevant to datacow)

| Feature | Impact |
|---|---|
| `style.BorderTitle(" text ")` | Removes `renderPanel()` manual border hack entirely |
| `lipgloss.HasDarkBackground(stdin, stdout)` | Explicit, reliable dark-mode detection |
| `lipgloss.LightDark(hasDark)(light, dark)` | Replaces `AdaptiveColor{}` struct |
| `BorderForegroundBlend(colors...)` | Gradient borders on active panes (cosmetic) |
| `Blend1D` / `Blend2D` | Color gradient utilities for header fills etc. (cosmetic) |
| `Style` is a pure value | No more global-renderer coupling at package init |

### Breaking Changes (migration cost)

- **Import path**: `github.com/charmbracelet/lipgloss` → `charm.land/lipgloss/v2` — touches
  every file that imports lipgloss
- **`AdaptiveColor` struct removed**: all uses in `internal/tui/style/style.go` need to
  change to `LightDark()` calls — requires detecting background at startup and threading
  the result into `style.go` (currently the style vars are package-level, initialised at
  import time)
- **`HasDarkBackground()` signature**: now takes `(io.Reader, io.Writer)` — must be called
  from `main.go` or `tui.New()`, not at init time
- **`WithWhitespaceForeground` / `WithWhitespaceBackground`** → `WithWhitespaceStyle(style)`
  — check if datacow uses these (probably not)
- **`renderer.NewStyle()` removed** — datacow doesn't use a custom renderer, so no impact

### Files That Would Change

- `internal/tui/app.go` — remove `renderPanel()`, use `style.PanelActive.BorderTitle(...)`
- `internal/tui/style/style.go` — rewrite all `AdaptiveColor{}` vars using `LightDark()`
- `cmd/main.go` or `internal/tui/app.go` — detect background at startup, pass to style init
- All files with `"github.com/charmbracelet/lipgloss"` imports — mechanical path change

### What Still Needs to Be Checked

#### 1. Bubble Tea compatibility — CRITICAL

Bubble Tea also has a v2. It is not confirmed whether Bubble Tea v1 works with
lipgloss v2, or whether upgrading lipgloss forces a Bubble Tea v2 upgrade at the
same time. If they must move together, the scope doubles.

Resolution: Bubbles v2's guide required all three to move together, and they
did.

#### 2. Bubbles compatibility

Bubbles has a v2 (`charm.land/bubbles/v2`) and moves with the others.

#### 3. `BorderTitle` API details

The context7 docs showed `style.BorderTitle(" text ")`, but the API does not
exist in v2.1.1. `renderPanel()` stays.

#### 4. `LightDark` + package-level style vars

`LightDark()` needs the terminal background at runtime, so package-level style
vars could not stay. The design that shipped is a `style.Theme` owned by `App`
and injected into each view, re-applied in place on `tea.BackgroundColorMsg`.

#### 5. v2 stability

v2 is stable (`bubbletea` v2.2.0, `lipgloss` v2.1.1, `bubbles` v2.2.2 as of
this migration).

### Recommendation (original)

Hold until Bubble Tea, Bubbles and Lip Gloss v2 are confirmed compatible,
`BorderTitle` covers the use case, and v2 reaches a stable release. The manual
`renderPanel()` workaround is self-contained and correct, so there was no
urgent reason to migrate before the ecosystem stabilised.
