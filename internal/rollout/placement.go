package rollout

import (
	"fmt"
	"slices"
	"strings"

	"github.com/virtdock/maintenance/internal/vd"
)

// placer follows virtdock's placement rules through a plan. virtdock checks
// each migration against where VMs are now, but a run moves many: two VMs
// of one rule must not both be planned onto the same node.
type placer struct {
	rules []vd.PlacementRule
	// at is where each rule VM is, as the plan has moved it so far.
	at map[string]string
}

func newPlacer(rules []vd.PlacementRule) *placer {
	p := &placer{rules: rules, at: map[string]string{}}
	for _, r := range rules {
		for _, w := range r.Where {
			if w.Node != "" {
				p.at[w.VM] = w.Node
			}
		}
	}
	return p
}

// conflicts reports whether moving vm to node would put it beside another
// VM of a required or a preferred rule.
func (p *placer) conflicts(vm, node string) (required, preferred bool) {
	for _, r := range p.rules {
		if len(p.others(r, vm, node)) > 0 {
			if r.Strict {
				required = true
			} else {
				preferred = true
			}
		}
	}
	return required, preferred
}

// others are the VMs of rule r besides vm that are on node.
func (p *placer) others(r vd.PlacementRule, vm, node string) []string {
	if !slices.Contains(r.VMs, vm) {
		return nil
	}
	var out []string
	for _, o := range r.VMs {
		if o != vm && p.at[o] == node {
			out = append(out, o)
		}
	}
	return out
}

// check adds the rules the planned move breaks to the VM's issues; a
// required rule blocks it, as virtdock would refuse the migration.
func (p *placer) check(vm *VMPlan, targetName string) {
	for _, r := range p.rules {
		others := p.others(r, vm.Name, vm.Target)
		if len(others) == 0 {
			continue
		}
		msg := fmt.Sprintf("Placement rule %q keeps it apart from %s, which %s on %s by then", r.Name, strings.Join(others, ", "),
			map[bool]string{true: "is", false: "are"}[len(others) == 1], targetName)
		if r.Strict {
			msg += " (a required rule, so virtdock refuses this migration)"
			vm.Blocked = true
		}
		if !slices.Contains(vm.Issues, msg) {
			vm.Issues = append(vm.Issues, msg)
		}
	}
}

// move records a planned migration.
func (p *placer) move(vm, node string) { p.at[vm] = node }
