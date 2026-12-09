- `agent-admin chain create NAME` creates a chain of agents: a triage
  agent that hands its plan over to a planner, which takes a snapper
  snapshot before anything changes and hands over to a fixer. The
  planner's snapshots, in the new task category `snapshots`, are
  promoted at creation (`--supervised-snapshots` keeps them needing
  approval; `--no-planner` leaves the planner out). The chain's
  templates are not offered for a single agent in Cockpit.
