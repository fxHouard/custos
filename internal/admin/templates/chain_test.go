package templates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdrahn/custos/internal/host"
)

// A chain template's role and its use of {next} are checked as it is
// loaded.
func TestChainTemplateChecks(t *testing.T) {
	a, _ := withTemplates(t)
	for _, c := range []struct {
		from, chain string
		edit        func(dir string)
		says        string
	}{
		{"chain-triage", "learner", nil, `chain "learner"`},
		{"chain-triage", "fixer", nil, "{next} is for a template that hands over"},
		{"triage", "", func(dir string) {
			f := filepath.Join(dir, "agent.yaml")
			b, _ := os.ReadFile(f)
			host.WriteFile(f, append(b, []byte("# hand over to {next}\n")...), 0o644)
		}, "{next} is for a template that hands over"},
		{"chain-planner", "planner", func(dir string) {
			f := filepath.Join(dir, "permissions.yaml")
			b, _ := os.ReadFile(f)
			host.WriteFile(f, []byte(strings.ReplaceAll(string(b), "{next}", "someone")), 0o644)
		}, "name the next agent as {next}"},
	} {
		dir := a.Path(filepath.Join(TemplatesSite, "my-"+c.from))
		copyTemplate(t, c.from, "my-"+c.from, dir)
		tf := filepath.Join(dir, "template.yaml")
		b, _ := os.ReadFile(tf)
		s := string(b)
		if i := strings.Index(s, "\nchain: "); i >= 0 {
			j := strings.Index(s[i+1:], "\n")
			s = s[:i] + s[i+1+j:]
		}
		if c.chain != "" {
			s += "chain: " + c.chain + "\n"
		}
		host.WriteFile(tf, []byte(s), 0o644)
		if c.edit != nil {
			c.edit(dir)
		}
		if _, err := getTemplate(a, "my-"+c.from); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s as %q: %v, want %q", c.from, c.chain, err, c.says)
		}
		os.RemoveAll(dir)
	}
}
