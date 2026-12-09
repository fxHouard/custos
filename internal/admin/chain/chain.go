// Package chain creates a chain of agents (CONTRACT.md §14a): a triage
// agent that hands its plan over to a planner, which takes a snapshot
// before anything changes and hands over to a fixer, each from its
// chain template and each permitted to delegate only to the next.
package chain

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/sdrahn/custos/internal/admin"
	"github.com/sdrahn/custos/internal/admin/promotion"
	"github.com/sdrahn/custos/internal/admin/templates"
	"github.com/sdrahn/custos/internal/config"
)

// Snapshots is the category of the planner's snapshot (§6a).
const Snapshots = "snapshots"

// suffixes are the agents' names in a chain: NAME-SUFFIX, by role.
var suffixes = map[string]string{"triage": "triage", "planner": "plan", "fixer": "fix"}

// MaxName is the longest chain name: its agents' names are valid.
const MaxName = 32 - len("-triage")

// Options are chain create's.
type Options struct {
	// NoPlanner leaves the planner out: triage hands over to the fixer
	// and nothing takes a snapshot first.
	NoPlanner bool
	// SupervisedSnapshots leaves the planner's snapshots supervised:
	// each needs a person's approval.
	SupervisedSnapshots bool
}

// Agent is the name of the chain's agent in role.
func Agent(name, role string) string { return name + "-" + suffixes[role] }

// Create creates the chain name: its agents, each from its chain
// template, and, unless opts say otherwise, the planner's snapshots
// promoted within the template's envelope. On an error nothing of it
// stays.
func Create(a *admin.Admin, name string, opts Options) error {
	if !config.ValidName(name) || len(name) > MaxName {
		return fmt.Errorf("%q is not a valid chain name: lower-case letters, digits and '-', starting with a letter, at most %d characters", name, MaxName)
	}
	if opts.NoPlanner && opts.SupervisedSnapshots {
		return errors.New("--supervised-snapshots is for the planner, which --no-planner leaves out")
	}
	if _, err := os.Stat(a.Path(admin.AgentsServer)); err != nil {
		return fmt.Errorf("a chain hands its work over by delegation, which is off: enable the gateway's server agents first (%s, user guide chapter 3)", admin.AgentsServer)
	}
	roles := []string{"triage", "planner", "fixer"}
	if opts.NoPlanner {
		roles = []string{"triage", "fixer"}
	}
	for _, r := range roles {
		if _, err := templates.ChainTemplate(a, r); err != nil {
			return err
		}
		if _, err := os.Stat(a.AgentDir(Agent(name, r))); err == nil {
			return fmt.Errorf("agent %s exists already: choose another chain name", Agent(name, r))
		}
	}
	// The last first: each agent's permission names the next.
	var made []string
	undo := func(err error) error {
		for _, n := range made {
			a.Delete(n, false)
		}
		return fmt.Errorf("chain %s was not created: %w", name, err)
	}
	for i := len(roles) - 1; i >= 0; i-- {
		link := templates.Link{Chain: name, Role: roles[i]}
		if i+1 < len(roles) {
			link.Next = Agent(name, roles[i+1])
		}
		n := Agent(name, roles[i])
		if err := templates.CreateChainAgent(a, n, "chain-"+roles[i], link); err != nil {
			if _, serr := os.Stat(a.AgentDir(n)); serr == nil {
				made = append(made, n)
			}
			return undo(err)
		}
		made = append(made, n)
	}
	snapshots := "none (--no-planner)"
	if !opts.NoPlanner {
		snapshots = "supervised: each needs approval (--supervised-snapshots)"
		if !opts.SupervisedSnapshots {
			if err := promote(a, Agent(name, "planner")); err != nil {
				return undo(err)
			}
			snapshots = "bounded within the planner template's envelope"
		}
	}
	var agents []string
	for _, r := range roles {
		agents = append(agents, Agent(name, r))
	}
	fmt.Fprintf(a.Out, "chain %s created: %s; snapshots: %s\n", name, strings.Join(agents, " → "), snapshots)
	return nil
}

// promote promotes the planner's snapshots (§6a: at chain create, despite
// readiness, recorded as any promotion).
func promote(a *admin.Admin, planner string) error {
	t, err := templates.ChainTemplate(a, "planner")
	if err != nil {
		return err
	}
	env, err := t.EnvelopeOf(Snapshots)
	if err != nil {
		return err
	}
	return promotion.Promote(a, planner, Snapshots, a.By, promotion.Promotion{
		Envelope:         env,
		Reason:           "agent-admin chain create: a snapshot before each change, without approval (CONTRACT.md §6a)",
		DespiteReadiness: true,
	})
}
