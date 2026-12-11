package rollout

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/virtdock/maintenance/internal/updates"
	"github.com/virtdock/maintenance/internal/vd"
)

// Cluster is the part of virtdock's API a run uses.
type Cluster interface {
	Nodes(ctx context.Context) ([]vd.Node, error)
	Node(ctx context.Context, id string) (vd.Node, error)
	Domains(ctx context.Context, node string) ([]vd.Domain, error)
	DomainAction(ctx context.Context, node, dom, action string) error
	MigratePlan(ctx context.Context, node, dom, target string) (vd.MigratePlan, error)
	Migrate(ctx context.Context, node, dom string, req vd.MigrateRequest) (vd.Job, error)
	WaitJob(ctx context.Context, id string, progress func(vd.Job)) error
	Power(ctx context.Context, node, action string) error
}

// Updater finds and installs updates.
type Updater interface {
	Check(ctx context.Context, node string, mock bool) (updates.Status, error)
	Apply(ctx context.Context, node string, mock, securityOnly bool, progress func(string)) (string, error)
	Get(node string) (updates.Result, bool)
}

// PlanRequest asks for a plan for some nodes, in the given order.
type PlanRequest struct {
	Nodes   []string `json:"nodes"`
	Options Options  `json:"options"`
	// VMs overrides the default action per node and VM:
	// node id -> VM name -> {action, target}.
	VMs map[string]map[string]VMChoice `json:"vms,omitempty"`
}

type VMChoice struct {
	Action string `json:"action"`
	Target string `json:"target,omitempty"`
}

// i64 converts a byte count, clamping instead of overflowing.
func i64(u uint64) int64 {
	if u > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(u)
}

// gibSigned formats a free-memory figure, which is negative when overcommitted.
func gibSigned(b int64) string { return fmt.Sprintf("%.1f GiB", float64(max(b, 0))/(1<<30)) }

// freeMem is a node's memory not assigned to VMs (negative when overcommitted).
func freeMem(n vd.Node) int64 { return i64(n.MemTotal()) - i64(n.Domains.MemAssigned) }

func active(state string) bool { return state == "running" || state == "paused" || state == "blocked" }

// Plan works out what a run will do: per node the VMs to move and where.
func Plan(ctx context.Context, c Cluster, u Updater, req PlanRequest) (*Run, error) {
	if len(req.Nodes) == 0 {
		return nil, fmt.Errorf("pick at least one node")
	}
	req.Options.normalize()
	all, err := c.Nodes(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[string]vd.Node{}
	for _, n := range all {
		byID[n.ID] = n
	}
	run := &Run{Status: Planned, Options: req.Options, Created: time.Now(), Events: []Event{}}

	// Memory free per node, updated as VMs get placed.
	free := map[string]int64{}
	for _, n := range all {
		free[n.ID] = freeMem(n)
	}
	order := map[string]int{}
	seen := map[string]bool{}
	for i, id := range req.Nodes {
		if seen[id] {
			return nil, fmt.Errorf("node %s is listed twice", id)
		}
		seen[id] = true
		order[id] = i
	}

	for i, id := range req.Nodes {
		n, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("no node %q", id)
		}
		nr := NodeRun{Node: id, Name: n.Name, Mock: n.Mock(), Status: Pending, Steps: newSteps(), VMs: []VMPlan{}}
		if n.Status != "online" {
			nr.Issues = append(nr.Issues, Issue{"error", n.Name + " is " + n.Status})
		}
		if !n.Mock() && !n.Capabilities.Exec {
			nr.Issues = append(nr.Issues, Issue{"error", "virtdock can't run commands on " + n.Name + " (only SSH and local nodes are supported)"})
		}
		if r, ok := u.Get(id); ok {
			nr.Updates, nr.Security, nr.RebootRequired, nr.Kernel = len(r.Packages), r.Security, r.RebootRequired, r.Kernel
			if r.Error != "" {
				nr.Issues = append(nr.Issues, Issue{"warn", "Last update check failed: " + r.Error})
			} else if !r.Checked.IsZero() && !r.CanApply {
				nr.Issues = append(nr.Issues, Issue{"error", "The SSH user may not install updates. " + r.Hint})
			} else if !r.Checked.IsZero() && !r.CanReboot && req.Options.Reboot != "never" {
				nr.Issues = append(nr.Issues, Issue{"warn", "The SSH user may not reboot. " + r.Hint})
			}
		} else {
			nr.Issues = append(nr.Issues, Issue{"info", "Not checked for updates yet; the run checks first."})
		}

		doms, err := c.Domains(ctx, id)
		if err != nil && n.Status == "online" {
			nr.Issues = append(nr.Issues, Issue{"error", "Listing VMs failed: " + err.Error()})
		}
		sort.Slice(doms, func(a, b int) bool { return doms[a].MemoryBytes > doms[b].MemoryBytes })
		for _, d := range doms {
			if !active(d.State) {
				continue
			}
			vm := VMPlan{Name: d.Name, State: d.State, MemoryBytes: d.MemoryBytes, VCPUs: d.VCPUs, Status: Pending}
			choice := req.VMs[id][d.Name]
			vm.Action = choice.Action
			if vm.Action == "" {
				vm.Action = ActMigrate
			}
			switch vm.Action {
			case ActMigrate:
				planMigration(ctx, c, n, all, free, order, i, &vm, choice.Target)
			case ActShutdown, ActLeave:
			default:
				return nil, fmt.Errorf("unknown action %q for %s", vm.Action, d.Name)
			}
			nr.VMs = append(nr.VMs, vm)
		}
		run.Nodes = append(run.Nodes, nr)
	}
	run.Issues = collectIssues(run)
	return run, nil
}

// planMigration picks a target for a VM and asks virtdock whether the move
// works. A VM that can't move is marked Blocked.
func planMigration(ctx context.Context, c Cluster, src vd.Node, all []vd.Node, free map[string]int64, order map[string]int, pos int, vm *VMPlan, want string) {
	mem := i64(vm.MemoryBytes)
	if want != "" {
		vm.Target = want
	} else {
		type cand struct {
			id    string
			fits  bool
			later bool // maintained later in this run: VMs would move twice
			free  int64
		}
		var cs []cand
		for _, n := range all {
			if n.ID == src.ID || n.Status != "online" || n.Mock() != src.Mock() {
				continue
			}
			o, inRun := order[n.ID]
			cs = append(cs, cand{n.ID, free[n.ID] >= mem, inRun && o > pos, free[n.ID]})
		}
		if len(cs) == 0 {
			vm.Blocked = true
			vm.Issues = append(vm.Issues, "No other online node to move it to")
			return
		}
		sort.Slice(cs, func(a, b int) bool {
			if cs[a].fits != cs[b].fits {
				return cs[a].fits
			}
			if cs[a].later != cs[b].later {
				return !cs[a].later
			}
			return cs[a].free > cs[b].free
		})
		vm.Target = cs[0].id
		if !cs[0].fits {
			vm.Issues = append(vm.Issues, fmt.Sprintf("Needs %s, but %s has only %s not assigned to VMs: its memory would be overcommitted",
				gib(vm.MemoryBytes), nameOf(all, cs[0].id), gibSigned(cs[0].free)))
		}
	}
	free[vm.Target] -= mem
	p, err := c.MigratePlan(ctx, src.ID, vm.Name, vm.Target)
	if err != nil {
		vm.Issues = append(vm.Issues, "Couldn't check the migration: "+err.Error())
		return
	}
	vm.CopyStorage = p.Suggested
	for _, is := range p.Issues {
		if is.Level == "error" {
			vm.Blocked = true
		}
		vm.Issues = append(vm.Issues, is.Msg)
	}
}

func collectIssues(run *Run) []Issue {
	var out []Issue
	for _, n := range run.Nodes {
		for _, is := range n.Issues {
			if is.Level == "error" {
				out = append(out, Issue{"error", n.Name + ": " + is.Msg})
			}
		}
		for _, vm := range n.VMs {
			if vm.Action == ActMigrate && vm.Blocked {
				out = append(out, Issue{"error", fmt.Sprintf("%s: %s can't be migrated (%s). Shut it down or leave it instead.",
					n.Name, vm.Name, strings.Join(vm.Issues, "; "))})
			}
		}
	}
	return out
}

// Blocked reports whether planning found a problem that stops the run.
func (r *Run) Blocked() bool {
	for _, is := range r.Issues {
		if is.Level == "error" {
			return true
		}
	}
	return false
}
