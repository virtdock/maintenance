package rollout

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/virtdock/maintenance/internal/kv"
	"github.com/virtdock/maintenance/internal/updates"
	"github.com/virtdock/maintenance/internal/vd"
)

// fakeCluster is an in-memory virtdock with mock nodes.
type fakeCluster struct {
	mu       sync.Mutex
	nodes    map[string]*vd.Node
	doms     map[string][]vd.Domain
	failMig  error
	migrated []string
	rules    []vd.PlacementRule
	// planErr: migrate-plan reports an error for these targets.
	planErr map[string]string
}

func newFake() *fakeCluster {
	f := &fakeCluster{nodes: map[string]*vd.Node{}, doms: map[string][]vd.Domain{}}
	for _, id := range []string{"a", "b", "c"} {
		n := &vd.Node{ID: id, Name: "node-" + id, Status: "online"}
		n.Endpoint.Kind = "mock"
		n.Info = &struct {
			Hostname    string `json:"hostname"`
			CPUs        int    `json:"cpus"`
			MemoryBytes uint64 `json:"memoryBytes"`
		}{MemoryBytes: 64 << 30}
		f.nodes[id] = n
	}
	f.nodes["c"].Domains.MemAssigned = 60 << 30 // nearly full
	f.doms["a"] = []vd.Domain{{Name: "web", State: "running", MemoryBytes: 4 << 30}, {Name: "db", State: "running", MemoryBytes: 8 << 30}, {Name: "off", State: "shutoff"}}
	return f
}

func (f *fakeCluster) Nodes(context.Context) ([]vd.Node, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []vd.Node
	for _, id := range []string{"a", "b", "c"} {
		out = append(out, *f.nodes[id])
	}
	return out, nil
}

func (f *fakeCluster) Node(_ context.Context, id string) (vd.Node, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return *f.nodes[id], nil
}

func (f *fakeCluster) Domains(_ context.Context, n string) ([]vd.Domain, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]vd.Domain(nil), f.doms[n]...), nil
}

func (f *fakeCluster) DomainAction(_ context.Context, n, d, action string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.doms[n] {
		if f.doms[n][i].Name == d {
			switch action {
			case "shutdown", "forceoff":
				f.doms[n][i].State = "shutoff"
			case "start":
				f.doms[n][i].State = "running"
			}
			return nil
		}
	}
	return errors.New("no such domain")
}

func (f *fakeCluster) MigratePlan(_ context.Context, _, _, target string) (vd.MigratePlan, error) {
	p := vd.MigratePlan{Suggested: "all"}
	if msg, ok := f.planErr[target]; ok {
		p.Issues = append(p.Issues, struct {
			Level string `json:"level"`
			Msg   string `json:"msg"`
		}{"error", msg})
	}
	return p, nil
}

func (f *fakeCluster) Placement(context.Context) ([]vd.PlacementRule, error) { return f.rules, nil }

func (f *fakeCluster) Migrate(_ context.Context, n, d string, req vd.MigrateRequest) (vd.Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failMig != nil {
		return vd.Job{}, f.failMig
	}
	for i, x := range f.doms[n] {
		if x.Name == d {
			f.doms[n] = append(f.doms[n][:i], f.doms[n][i+1:]...)
			f.doms[req.Target] = append(f.doms[req.Target], x)
			f.migrated = append(f.migrated, fmt.Sprintf("%s:%s->%s", d, n, req.Target))
			return vd.Job{ID: "j"}, nil
		}
	}
	return vd.Job{}, errors.New("no such domain")
}

func (f *fakeCluster) WaitJob(context.Context, string, func(vd.Job)) error { return nil }
func (f *fakeCluster) Power(context.Context, string, string) error         { return nil }

func waitStatus(t *testing.T, m *Manager, id string, want ...string) Run {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		r, _ := m.Get(id)
		for _, w := range want {
			if r.Status == w {
				return r
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	r, _ := m.Get(id)
	t.Fatalf("run status %s, want %v (error %q)", r.Status, want, r.Error)
	return r
}

func newManager(t *testing.T, f *fakeCluster) (*Manager, *updates.Service) {
	svc := updates.NewService(nil)
	svc.Sim.Delay = time.Millisecond
	m, err := NewManager(f, svc, svc.Sim, kv.NewFiles(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	m.Poll, m.SimBoot, m.Settle = 10*time.Millisecond, 50*time.Millisecond, 0
	return m, svc
}

func TestPlanPicksTargetWithRoom(t *testing.T) {
	f := newFake()
	_, svc := newManager(t, f)
	run, err := Plan(context.Background(), f, svc, PlanRequest{Nodes: []string{"a"}})
	if err != nil {
		t.Fatal(err)
	}
	vms := run.Nodes[0].VMs
	if len(vms) != 2 || vms[0].Name != "db" { // biggest first; shutoff VMs aren't moved
		t.Fatalf("vms %+v", vms)
	}
	for _, v := range vms {
		if v.Target != "b" || v.CopyStorage != "all" {
			t.Errorf("%s: target %s copy %q, want b (c is full)", v.Name, v.Target, v.CopyStorage)
		}
	}
}

func TestRollingRun(t *testing.T) {
	f := newFake()
	m, svc := newManager(t, f)
	ctx := context.Background()
	if _, err := svc.Check(ctx, "a", true); err != nil {
		t.Fatal(err)
	}
	run, err := m.Start(ctx, PlanRequest{
		Nodes:   []string{"a", "b"},
		Options: Options{Reboot: "always", ReturnVMs: true},
		VMs:     map[string]map[string]VMChoice{"a": {"web": {Action: ActShutdown}}},
	}, "tester")
	if err != nil {
		t.Fatal(err)
	}
	r := waitStatus(t, m, run.ID, Done, Attention)
	if r.Status != Done {
		t.Fatalf("run failed: %s", r.Error)
	}
	a := r.Nodes[0]
	for _, s := range a.Steps {
		if s.Status != Done {
			t.Errorf("node a step %s: %s %s %s", s.Kind, s.Status, s.Detail, s.Error)
		}
	}
	// db went to b and came back; web was shut down and started again.
	doms, _ := f.Domains(ctx, "a")
	state := map[string]string{}
	for _, d := range doms {
		state[d.Name] = d.State
	}
	if state["db"] != "running" || state["web"] != "running" {
		t.Errorf("VMs on a after the run: %v (migrations %v)", state, f.migrated)
	}
	if st, _ := svc.Get("a"); len(st.Packages) != 0 || st.RebootRequired {
		t.Errorf("a should be up to date: %+v", st.Status)
	}
	// Run is saved and survives a restart.
	m2, err := NewManager(f, svc, svc.Sim, m.store)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := m2.Get(run.ID); !ok || got.Status != Done {
		t.Errorf("reloaded run: %v %s", ok, got.Status)
	}
}

func TestFailureRetryAndAbort(t *testing.T) {
	f := newFake()
	f.failMig = errors.New("connection refused")
	m, _ := newManager(t, f)
	run, err := m.Start(context.Background(), PlanRequest{Nodes: []string{"a"}}, "")
	if err != nil {
		t.Fatal(err)
	}
	r := waitStatus(t, m, run.ID, Attention)
	if r.Nodes[0].Steps[0].Status != Attention {
		t.Fatalf("drain should fail: %+v", r.Nodes[0].Steps[0])
	}
	if _, err := m.Start(context.Background(), PlanRequest{Nodes: []string{"b"}}, ""); err == nil {
		t.Error("a second run should be refused while one needs attention")
	}
	f.mu.Lock()
	f.failMig = nil
	f.mu.Unlock()
	if _, err := m.Action(run.ID, "retry", "tester"); err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, m, run.ID, Done, Attention)
	if r.Status != Done {
		t.Fatalf("after retry: %s", r.Error)
	}

	// A paused run can be aborted.
	run2, err := m.Start(context.Background(), PlanRequest{Nodes: []string{"b", "a"}, Options: Options{PauseBetween: true}}, "")
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, m, run2.ID, Paused)
	if _, err := m.Action(run2.ID, "abort", ""); err != nil {
		t.Fatal(err)
	}
	if r, _ := m.Get(run2.ID); r.Status != Aborted || r.Nodes[0].Status != Done {
		t.Errorf("aborted run: %s, first node %s", r.Status, r.Nodes[0].Status)
	}
}

func TestInterruptedRunIsParked(t *testing.T) {
	r := &Run{ID: "x", Status: Running, Nodes: []NodeRun{{Name: "n", Status: Running, Steps: newSteps()}}}
	r.Nodes[0].Steps[1].Status = Running
	interrupted(r)
	if r.Status != Paused || r.Nodes[0].Steps[1].Status != Pending || r.Note == "" {
		t.Fatalf("%+v", r)
	}
}
