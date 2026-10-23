---
title: Learning
description: How gpsu learns a quieter curve from its own readings
weight: 7
---

Learning is off for every server until an admin turns it on. It learns only from readings taken while gpsu drove the fans. Observe mode teaches it nothing. Neither does a server without power readings.

Once a day, learning looks for stretches where the fan speed held and the readings settled. From them it estimates how far each fan speed keeps the hottest CPU above the inlet. It then moves each curve point one step toward the slowest speed that keeps the hottest CPU under the target minus the margin. A point without enough evidence stays where it is. A learned curve never leaves the hard limits. Each proposal is a revision by gpsu that says what it changed. The `learning` block sets the target and how far a proposal may go:

```yaml
learning:
  target: 70      # the hottest a CPU should run, in °C
  margin: 3       # how far under the target a prediction must stay
  step: 2         # the most a point moves in one day, in percent
  window: 168h    # how far back the readings reach, at most the raw retention
  minWindows: 3   # the fewest steady stretches a point needs to move
  at: "04:00"     # when learning runs each day
```
