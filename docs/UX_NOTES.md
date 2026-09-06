# UX design notes

## Who is using this, and under what conditions

The primary user is an IT/support technician during an active
incident — possibly stressed, possibly working over a slow SSH link or
a serial console, possibly at 2am. Design research for this project
centered on one question: **what does an interface need to get right
when the user cannot afford to misread it?**

Assumptions validated against the runbook (`docs/RUNBOOK.md`):
- The user may have no mouse and, in the worst case, no graphical
  terminal at all (serial console).
- The user is watching for *change* (a new PXE lease appearing, a
  service going from healthy to unhealthy) more than reading dense
  detail.
- A wrong keypress on a destructive action must be recoverable —
  hence a mandatory two-step confirm-then-sign flow, never a single
  keystroke that immediately wipes a machine.

## Two surfaces, one API, different jobs

| Surface | When it's used | Design priority |
|---|---|---|
| TUI (Bubble Tea) | During the incident, primary | Speed, unambiguous status, zero mouse dependency |
| Web dashboard (React) | Before/after, or as a secondary "big screen" view | Legibility from a distance, calmer pace, more detail per glance |

Both read from the same `internal/api` JSON endpoint, so status
information can never drift between the two views — a deliberate
decision to avoid the two UIs disagreeing about ground truth during an
incident, which would be worse than only having one UI.

## Interaction patterns and why

- **Color coding (green/amber/red) never stands alone.** Every status
  LED is paired with a text label ("ONLINE"/"OFFLINE", "PASS"/"FAIL")
  because color-only status fails for colorblind users and degrades
  badly on limited/monochrome terminals over serial.
- **Single-key navigation in the TUI** (`↑`/`↓`/`j`/`k`/`q`) mirrors
  vim/less conventions that most IT/ops technicians already have
  muscle memory for — the goal is zero learning curve under stress.
- **Destructive actions require an explicit confirmation screen with
  the exact action and target host name shown, then a hardware key
  touch.** This is deliberately *friction*, not an oversight — see
  `docs/SECURITY.md` for the reasoning. UX research and security
  requirements agree here: a technician should never be able to
  destroy the wrong host by hitting a key twice quickly.
- **The web dashboard is read-only.** This was a specific design
  decision after considering (and rejecting) mirroring full TUI
  functionality into the browser: a second surface with equal
  destructive power doubles the attack surface and the chance of an
  action being triggered from the "wrong" screen during a stressful
  moment. Keeping one authoritative surface for actions, and one calm
  read-only surface for observation, is safer than making both
  surfaces fully capable.

## Visual language of the web dashboard

The React dashboard is deliberately styled as a physical equipment-rack
control panel (LED-style status indicators, routed panel labels,
hairline "bay" dividers, all-monospace type) rather than a generic
SaaS admin dashboard. This isn't just aesthetic: it reinforces that the
user is looking at the state of *real physical network equipment*, not
a cloud console, and keeps the visual language consistent with the
TUI's own terminal aesthetic so switching between the two surfaces
doesn't feel like switching products.
