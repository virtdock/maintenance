package rollout

import (
	"context"
	"strings"
	"testing"

	"github.com/virtdock/maintenance/internal/vd"
)

func rule(name string, strict bool, where map[string]string) vd.PlacementRule {
	r := vd.PlacementRule{Name: name, Strict: strict}
	for vm, node := range where {
		r.VMs = append(r.VMs, vm)
		r.Where = append(r.Where, struct {
			VM   string `json:"vm"`
			Node string `json:"node,omitempty"`
		}{vm, node})
	}
	return r
}

func plan(t *testing.T, f *fakeCluster) map[string]VMPlan {
	t.Helper()
	_, svc := newManager(t, f)
	run, err := Plan(context.Background(), f, svc, PlanRequest{Nodes: []string{"a"}})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]VMPlan{}
	for _, v := range run.Nodes[0].VMs {
		out[v.Name] = v
	}
	return out
}

func TestPlanTriesTheNextTargetOnError(t *testing.T) {
	f := newFake()
	f.planErr = map[string]string{"b": "virt2's CPU can't run the VM's CPU model"}
	vms := plan(t, f)
	if v := vms["web"]; v.Target != "c" || v.Blocked {
		t.Errorf("web: %+v, want c (b has an error)", v)
	}
}

func TestPlanKeepsRuleVMsApart(t *testing.T) {
	// web and db are both on a; b has the most room, c is nearly full but
	// fits web.
	f := newFake()
	f.rules = []vd.PlacementRule{rule("pair", true, map[string]string{"web": "a", "db": "a"})}
	vms := plan(t, f)
	if vms["db"].Target != "b" || vms["web"].Target != "c" || vms["web"].Blocked || vms["db"].Blocked {
		t.Errorf("want db → b and web → c: %+v", vms)
	}
}

func TestPlanRuleWithNowhereElse(t *testing.T) {
	for _, strict := range []bool{false, true} {
		f := newFake()
		f.nodes["c"].Status = "offline"
		f.rules = []vd.PlacementRule{rule("pair", strict, map[string]string{"web": "a", "db": "a"})}
		web := plan(t, f)["web"]
		if web.Target != "b" || web.Blocked != strict {
			t.Errorf("strict=%v: web %+v", strict, web)
		}
		if !strings.Contains(strings.Join(web.Issues, ";"), `Placement rule "pair" keeps it apart from db, which is on node-b by then`) {
			t.Errorf("strict=%v: issues %q", strict, web.Issues)
		}
	}
}
