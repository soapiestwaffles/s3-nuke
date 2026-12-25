---
name: S3 Nuke
description: Desktop and full-screen terminal controls for inspecting and emptying an S3 bucket.
colors:
  base: "#0b111b"
  field: "#142335"
  rule: "#405977"
  sub: "#a8bfd8"
  ink: "#e0edff"
  signal: "#7cdfff"
  selected: "#183c51"
  pressed: "#9de9ff"
  inverse: "#07131e"
  probe: "#ffbd66"
  danger: "#ff9d9a"
  danger-field: "#341d25"
  terminal-rule: "#415571"
  terminal-sub: "#a4b6ce"
  terminal-ink: "#d5e2f0"
  terminal-bright: "#edf5f8"
  terminal-probe: "#ffb95c"
  terminal-alert: "#ff947b"
typography:
  target:
    fontFamily: "Share Tech Mono, Menlo, monospace"
    fontSize: "clamp(24px,2.9vw,44px)"
    fontWeight: 400
    lineHeight: 1.12
    letterSpacing: "-.032em"
  reading:
    fontSize: "clamp(20px,2vw,32px)"
    fontWeight: 400
    lineHeight: 1.15
  body:
    fontFamily: "Share Tech Mono, Menlo, monospace"
    fontSize: "clamp(15px,1.35vw,18px)"
    fontWeight: 400
    lineHeight: 1.3
  frame:
    fontSize: "1em"
    fontWeight: 400
    lineHeight: 1
    letterSpacing: ".025em"
rounded:
  square: "0px"
spacing:
  pad: "clamp(14px,1.45vw,24px)"
  gap: "12px"
  button: "7px 12px"
components:
  bucket-current:
    backgroundColor: "{colors.signal}"
    textColor: "{colors.inverse}"
    padding: "clamp(8px,1.4vh,16px) 9px"
  filter:
    textColor: "{colors.sub}"
    padding: "8px 40px 11px 6px"
  metric:
    textColor: "{colors.sub}"
    padding: "{spacing.button}"
  metric-pressed:
    backgroundColor: "{colors.selected}"
    textColor: "{colors.pressed}"
    padding: "{spacing.button}"
  observation:
    textColor: "{colors.probe}"
    padding: "{spacing.button}"
  review:
    backgroundColor: "{colors.danger-field}"
    textColor: "{colors.danger}"
    rounded: "{rounded.square}"
    padding: "8px 15px"
  review-hover:
    backgroundColor: "{colors.danger}"
    textColor: "{colors.base}"
  cancel:
    textColor: "{colors.ink}"
    padding: "11px 16px"
---

# S3 Nuke design system

## Overview

### Rack terminal

Keep the selected bucket and its history in one field of view. A narrow list sits beside square frames whose titles interrupt the top border. The largest text identifies the target. The chart gets the remaining space.

Use the same arrangement in a terminal cell grid. Keep mode, AWS profile and worker count above the workspace. Leave deletion review below the readings, away from inspection controls.

### Key characteristics

- A single selected bucket and a single daily trace.
- Tall monospaced type for names, dates, values and keys.
- A movable amber cursor paired with the observed date and value.

## Colors

Cyan carries selection and measurements against dark blue. Amber marks the sample under inspection. Coral warns about live access and destructive actions.

### Primary

- **Signal** (#7cdfff) marks the trace, frame titles and active row on both surfaces. Desktop focus uses a 2px signal outline with a 2px offset.
- **Probe** (#ffbd66 desktop, #ffb95c terminal) ties the cursor to its reading. The desktop also uses amber for offline mode.
- **Danger** (#ff9d9a desktop, #ff947b terminal) accompanies explicit text about consequences or live AWS access.

### Neutral

- **Base** (#0b111b) runs behind both panes. Desktop fields use #142335. Rules separate regions without filling each frame.
- **Ink** (#e0edff desktop, #d5e2f0 terminal) carries primary text. Subdued text carries metadata, axes and hints.

**Sample inspection.** Keep the latest estimate in place as the cursor moves. Show the selected sample's UTC date and value together.

## Typography

The desktop uses Share Tech Mono with Menlo and monospace fallbacks. Use regular weight, tabular numbers and no ligatures. The terminal inherits the user's font and uses bold for the target, active selection and warnings.

### Hierarchy

- **Target** (24–44px) wraps long bucket names beside the clipped README bucket and cloud.
- **Readings** (20–32px) distinguish values from labels. The floating sample value uses 1.32em.
- **Body** (15–18px) sets the working size. Frame titles use uppercase at 1em and key hints use .92em.

## Layout

Desktop opens at 1130 × 760 with an 850 × 620 minimum. Keep the window fixed and scroll the list, detail pane and dialog independently. The rail occupies 23.5vw bounded to 236–360px. Use the same 14–24px gutter at the edges and between panes. Tighten plot margins and reading padding at widths up to 960px or heights up to 680px.

The terminal rail takes one third of the width, bounded to 24–48 columns. Leave one column between frames. Fit optional statistics only when space permits. Below 72 × 20 cells show a resize prompt or the stop key during deletion.

## Elevation & Depth

Keep frames flat. Only the desktop dialog casts a shadow (`0 24px 70px #0008`) over a dimmed backdrop. Its 160ms entrance runs only when motion preferences allow. Terminal review replaces the panes with a centered frame.

## Shapes

Use square corners, 1px desktop rules and single-line terminal borders. Keep related readings in one divided strip. The desktop trace steps between consecutive days and uses square sample markers. The terminal draws the trace in Braille cells.

## Components

**Bucket list.** Place the filter above the rows. Invert the current row to cyan with dark text. A desktop hover uses the field color and leaves the selected row intact. Keep the full target name available in review.

**History.** Place object count and storage size beside the 7d and 30d controls. Desktop pressed buttons use a darker blue fill. The terminal brackets the active metric. Start at the latest observation and move between measured points. Replace unavailable charts with a loading, empty or error message. Desktop shows absolute change. The terminal shows percentage change when the first value is positive and space permits.

| Browse action | Desktop | Full-screen terminal |
| --- | --- | --- |
| Filter | `/` | `/`, then Enter to apply or Esc to clear |
| Choose bucket | Tab to row, then Enter | ↑ / ↓ |
| Metric and range | `m` and `t` | Tab or `m`, then `t` for range |
| Inspect samples | ← / → or pointer, Home / End on chart | ← / → |
| Open review | Activate **Review deletion** | Enter |
| Cancel review | Esc or Cancel | Esc |
| Stop running work | Activate **Stop** | Esc or Ctrl+C |

**Deletion review.** Show the target again and explain that removing all versions and delete markers is permanent. Require the exact name before a separate confirmation. Desktop focuses Cancel and keeps the final button disabled until the permanence box is checked. The terminal requires `y` at the final prompt. Show removed and failed counts, elapsed time and any errors. Stopping leaves completed deletions in effect.

## Do's and Don'ts

### Do

- **Do** leave a gap for missing days and plot a measured zero on the baseline.
- **Do** distinguish offline simulation from live AWS access in text.

### Don't

- **Don't** infer cleanup success from CloudWatch estimates. Use the operation result.
- **Don't** turn the four desktop readings into a grid of dashboard cards.
