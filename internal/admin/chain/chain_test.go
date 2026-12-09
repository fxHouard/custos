package chain

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdrahn/custos/internal/admin"
	"github.com/sdrahn/custos/internal/admin/admintest"
	"github.com/sdrahn/custos/internal/admin/templates"
	"github.com/sdrahn/custos/internal/config"
	"github.com/sdrahn/custos/internal/host"
	"github.com/sdrahn/custos/internal/journal"
)

// withChains is agent-admin with the shipped categories and templates,
// delegation on, and root's records in the memory returned.
func withChains(t *testing.T) (*admin.Admin, *journal.Memory) {
	t.Helper()
	a, _ := admintest.New(t)
	admintest.Categories(t, a)
	admintest.CopyTree(t, admintest.Repo("templates"), a.Path(templates.TemplatesVendor))
	b, err := os.ReadFile(admintest.Repo("gateway", "servers.d", "agents.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	host.WriteFile(a.Path(admin.AgentsServer), b, 0o644)
	mem := &journal.Memory{}
	a.Journal = func(string) journal.Logger { return mem }
	a.By = "alice"
	return a, mem
}

// delegatesTo are the agents the agent's permissions let it delegate to.
func delegatesTo(t *testing.T, a *admin.Admin, name string) []string {
	t.Helper()
	d, err := a.ReadGateway(name)
	if err != nil {
		t.Fatal(err)
	}
	var to []string
	for _, p := range d.Permissions {
		if p["server"] == "agents" {
			to = append(to, p["args"].(map[string]any)["agent"].(string))
		}
	}
	return to
}

func TestCreate(t *testing.T) {
	a, mem := withChains(t)
	if err := Create(a, "web", Options{}); err != nil {
		t.Fatal(err)
	}
	for role, next := range map[string]string{"triage": "web-plan", "planner": "web-fix", "fixer": ""} {
		n := Agent("web", role)
		l, err := templates.ChainLink(a, n)
		if err != nil || l == nil || l.Chain != "web" || l.Role != role || l.Next != next {
			t.Errorf("%s: link %+v %v", n, l, err)
		}
		if templates.Recorded(a, n) != "chain-"+role {
			t.Errorf("%s: template %q", n, templates.Recorded(a, n))
		}
		to := delegatesTo(t, a, n)
		if (next == "" && len(to) != 0) || (next != "" && (len(to) != 1 || to[0] != "^"+next+"$")) {
			t.Errorf("%s delegates to %v, want %q", n, to, next)
		}
		cfg, err := config.Load(a.AgentDir(n))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(cfg.Instruction, templates.Next) || (next != "" && !strings.Contains(cfg.Instruction, next)) {
			t.Errorf("%s: instruction names the next agent wrongly:\n%s", n, cfg.Instruction)
		}
	}
	d, _ := a.ReadGateway("web-plan")
	if c := d.Categories[Snapshots]; c == nil || c.Mode != "bounded" || !strings.HasPrefix(c.PromotedBy, "alice ") || c.Envelope.Rate == nil {
		t.Errorf("planner's snapshots: %+v", c)
	}
	if d.Mode != "supervised" {
		t.Errorf("planner mode %s", d.Mode)
	}
	if d, _ := a.ReadGateway("web-triage"); d.Mode != "advisory" || len(d.Categories) != 0 {
		t.Errorf("triage: %s %v", d.Mode, d.Categories)
	}
	r := mem.Events(journal.CategoryPromoted)
	if len(r) != 1 || r[0].Fields["CATEGORY"] != Snapshots || r[0].Fields["BY"] != "alice" || !strings.Contains(r[0].Fields["REASON"], "chain create") {
		t.Errorf("promotion records: %v", mem.Records)
	}

	// Compare and apply keep the agent's place in the chain.
	cs, err := templates.Compare(a, []string{"web-triage", "web-plan", "web-fix"}, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cs {
		if c.Error != "" || !c.Configuration.Same || !c.Permissions.Same {
			t.Errorf("compare %s: %+v %+v %+v", c.Agent, c.Error, c.Configuration, c.Permissions)
		}
	}
	if err := templates.Apply(a, "web-triage", "", true, true); err != nil {
		t.Fatal(err)
	}
	if to := delegatesTo(t, a, "web-triage"); len(to) != 1 || to[0] != "^web-plan$" {
		t.Errorf("after apply: delegates to %v", to)
	}
	if err := templates.Apply(a, "web-triage", "chain-fixer", true, true); err == nil || !strings.Contains(err.Error(), "not its triage") {
		t.Errorf("applied the fixer's template to the triage: %v", err)
	}
	if err := templates.Apply(a, "web-triage", "triage", true, true); err == nil || !strings.Contains(err.Error(), "no chain template") {
		t.Errorf("applied a single agent's template in a chain: %v", err)
	}

	if err := Create(a, "web", Options{}); err == nil || !strings.Contains(err.Error(), "exists already") {
		t.Errorf("created chain web twice: %v", err)
	}
}

func TestCreateOptions(t *testing.T) {
	a, mem := withChains(t)
	if err := Create(a, "db", Options{SupervisedSnapshots: true}); err != nil {
		t.Fatal(err)
	}
	if d, _ := a.ReadGateway("db-plan"); d.Categories[Snapshots] != nil {
		t.Errorf("supervised snapshots promoted: %+v", d.Categories[Snapshots])
	}
	if len(mem.Events(journal.CategoryPromoted)) != 0 {
		t.Errorf("records: %v", mem.Records)
	}
	if err := Create(a, "net", Options{NoPlanner: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a.AgentDir("net-plan")); err == nil {
		t.Error("--no-planner created a planner")
	}
	if to := delegatesTo(t, a, "net-triage"); len(to) != 1 || to[0] != "^net-fix$" {
		t.Errorf("without planner: triage delegates to %v", to)
	}
}

func TestCreateRefuses(t *testing.T) {
	a, _ := withChains(t)
	for _, c := range []struct {
		name string
		opts Options
		says string
	}{
		{"Web", Options{}, "not a valid chain name"},
		{strings.Repeat("a", MaxName+1), Options{}, "not a valid chain name"},
		{"web", Options{NoPlanner: true, SupervisedSnapshots: true}, "--no-planner leaves out"},
	} {
		if err := Create(a, c.name, c.opts); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%q %+v: %v, want %q", c.name, c.opts, err, c.says)
		}
	}
	// A single agent from a chain template is refused.
	if err := templates.Create(a, "lone", "chain-triage", ""); err == nil || !strings.Contains(err.Error(), "agent-admin chain create") {
		t.Errorf("chain template created on its own: %v", err)
	}
	// An agent in the way: nothing of the chain is created.
	f := filepath.Join(t.TempDir(), "a.yaml")
	os.WriteFile(f, []byte("version: 1\nname: web-fix\nmodel: {provider: openai, name: m, endpoint: \"http://ai:8000/v1\"}\ngateway: {servers: [systemd]}\n"), 0o644)
	if err := a.Create("web-fix", f); err != nil {
		t.Fatal(err)
	}
	if err := Create(a, "web", Options{}); err == nil || !strings.Contains(err.Error(), "agent web-fix exists already") {
		t.Errorf("chain over an agent: %v", err)
	}
	for _, n := range []string{"web-triage", "web-plan"} {
		if _, err := os.Stat(a.AgentDir(n)); err == nil {
			t.Errorf("%s created", n)
		}
	}
	// Without delegation there is no chain.
	os.Remove(a.Path(admin.AgentsServer))
	if err := Create(a, "db", Options{}); err == nil || !strings.Contains(err.Error(), "delegation, which is off") {
		t.Errorf("chain without delegation: %v", err)
	}
	// Snapshots not enabled on the host: the fixer is made first, and
	// nothing of the chain stays.
	host.WriteFile(a.Path(admin.AgentsServer), []byte("run_as: custos-delegate\n"), 0o644)
	if err := a.InitDiagnosticsOnly("alice"); err != nil {
		t.Fatal(err)
	}
	if err := a.Enable("alice", []string{"config-lifecycle"}, false); err != nil {
		t.Fatal(err)
	}
	if err := Create(a, "db", Options{}); err == nil || !strings.Contains(err.Error(), "agent-admin enable snapshots") {
		t.Errorf("chain created with snapshots disabled: %v", err)
	}
	for _, n := range []string{"db-triage", "db-plan", "db-fix"} {
		if _, err := os.Stat(a.AgentDir(n)); err == nil {
			t.Errorf("%s stayed after a failed chain create", n)
		}
	}
}
