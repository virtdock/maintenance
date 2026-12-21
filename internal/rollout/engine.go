package rollout

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/virtdock/maintenance/internal/kv"
	"github.com/virtdock/maintenance/internal/vd"
)

// Rebooter fakes reboots of mock nodes.
type Rebooter interface{ Reboot(node string) }

// Manager runs and remembers rollouts. One run is active at a time.
type Manager struct {
	c     Cluster
	u     Updater
	sim   Rebooter
	store kv.Store

	// Timing, shortened in tests.
	Poll    time.Duration
	SimBoot time.Duration
	Settle  time.Duration

	mu      sync.Mutex
	runs    map[string]*Run
	cancel  map[string]context.CancelFunc
	looping map[string]bool
}

const keepRuns = 30

// NewManager loads the runs kept in store (nil keeps nothing).
func NewManager(c Cluster, u Updater, sim Rebooter, store kv.Store) (*Manager, error) {
	m := &Manager{c: c, u: u, sim: sim, store: store, Poll: 3 * time.Second, SimBoot: 8 * time.Second, Settle: 10 * time.Second,
		runs: map[string]*Run{}, cancel: map[string]context.CancelFunc{}, looping: map[string]bool{}}
	if store == nil {
		return m, nil
	}
	saved, err := store.List(context.Background(), runsPrefix)
	if err != nil {
		return nil, err
	}
	for _, e := range saved {
		var r Run
		if json.Unmarshal(e.Value, &r) != nil || r.ID == "" {
			slog.Warn("skipping unreadable run", "key", e.Key)
			continue
		}
		if r.Status == Running || r.Status == Pending {
			interrupted(&r)
		}
		m.runs[r.ID] = &r
	}
	return m, nil
}

// interrupted parks a run that was running when the plugin stopped.
func interrupted(r *Run) {
	r.Status = Paused
	where := ""
	for i := range r.Nodes {
		for j := range r.Nodes[i].Steps {
			s := &r.Nodes[i].Steps[j]
			if s.Status == Running {
				s.Status = Pending
				where = fmt.Sprintf(" during “%s” on %s", s.Title, r.Nodes[i].Name)
			}
		}
		for j := range r.Nodes[i].VMs {
			if r.Nodes[i].VMs[j].Status == Running {
				r.Nodes[i].VMs[j].Status = Pending
			}
		}
	}
	r.Note = "The plugin was restarted" + where + ". Press Continue to pick up where it stopped."
	r.Events = append(r.Events, Event{Time: time.Now(), Level: "warn", Msg: "Interrupted" + where})
}

func newID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return time.Now().UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

// Runs are kept under "runs/<id>".
const runsPrefix = "runs/"

// save stores a run. Call with m.mu held: that keeps saves of a run in
// order. Saving goes to virtdock, on the same machine, and kv.Timeout
// bounds it.
func (m *Manager) save(r *Run) {
	if m.store == nil {
		return
	}
	if err := m.store.Put(context.Background(), runsPrefix+r.ID, r); err != nil {
		slog.Error("saving run", "run", r.ID, "err", err)
	}
}

// prune forgets the oldest finished runs beyond keepRuns. Call with m.mu
// held.
func (m *Manager) prune() {
	var old []*Run
	for _, r := range m.runs {
		if !r.Active() {
			old = append(old, r)
		}
	}
	if len(old) <= keepRuns {
		return
	}
	sort.Slice(old, func(i, j int) bool { return old[i].Created.After(old[j].Created) })
	for _, r := range old[keepRuns:] {
		delete(m.runs, r.ID)
		if m.store != nil {
			if err := m.store.Delete(context.Background(), runsPrefix+r.ID); err != nil {
				slog.Error("deleting run", "run", r.ID, "err", err)
			}
		}
	}
}

func clone(r *Run) Run {
	var out Run
	b, _ := json.Marshal(r)
	_ = json.Unmarshal(b, &out)
	return out
}

// List returns all runs, newest first, without step logs.
func (m *Manager) List() []Run {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Run, 0, len(m.runs))
	for _, r := range m.runs {
		c := clone(r)
		for i := range c.Nodes {
			for j := range c.Nodes[i].Steps {
				c.Nodes[i].Steps[j].Log = nil
			}
		}
		if len(c.Events) > 5 {
			c.Events = c.Events[len(c.Events)-5:]
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	return out
}

func (m *Manager) Get(id string) (Run, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[id]
	if !ok {
		return Run{}, false
	}
	return clone(r), true
}

// ActiveRun returns the run in progress, if any.
func (m *Manager) ActiveRun() (Run, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.runs {
		if r.Active() {
			return clone(r), true
		}
	}
	return Run{}, false
}

// Busy reports whether a node is part of an active run.
func (m *Manager) Busy(node string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.runs {
		if !r.Active() {
			continue
		}
		for _, n := range r.Nodes {
			if n.Node == node && n.Status != Done && n.Status != Skipped {
				return true
			}
		}
	}
	return false
}

// Start plans and starts a run.
func (m *Manager) Start(ctx context.Context, req PlanRequest, user string) (Run, error) {
	if r, ok := m.ActiveRun(); ok {
		return Run{}, fmt.Errorf("a maintenance run is already in progress (%s); finish or abort it first", r.ID)
	}
	run, err := Plan(ctx, m.c, m.u, req)
	if err != nil {
		return Run{}, err
	}
	if run.Blocked() {
		return *run, errors.New("the plan has problems: " + run.Issues[0].Msg)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.runs {
		if r.Active() {
			return Run{}, errors.New("a maintenance run is already in progress")
		}
	}
	run.ID, run.CreatedBy, run.Status, run.Started = newID(), user, Running, time.Now()
	names := make([]string, len(run.Nodes))
	for i, n := range run.Nodes {
		names[i] = n.Name
	}
	run.Events = append(run.Events, Event{Time: time.Now(), Level: "info", Msg: fmt.Sprintf("%s started maintenance of %s", orSomeone(user), strings.Join(names, ", "))})
	m.runs[run.ID] = run
	m.prune()
	m.save(run)
	m.spawn(run.ID)
	return clone(run), nil
}

func orSomeone(u string) string {
	if u == "" {
		return "Someone"
	}
	return u
}

// spawn starts the run loop if it isn't running. Call with m.mu held.
func (m *Manager) spawn(id string) {
	if m.looping[id] {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel[id], m.looping[id] = cancel, true
	go m.loop(ctx, id)
}

// Action controls a run: pause, continue, retry, skip, skip-node, abort.
func (m *Manager) Action(id, action, user string) (Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[id]
	if !ok {
		return Run{}, errors.New("no such run")
	}
	if !r.Active() {
		return Run{}, fmt.Errorf("the run is %s", r.Status)
	}
	i := r.Current()
	ev := func(level, msg string) {
		r.Events = append(r.Events, Event{Time: time.Now(), Level: level, Msg: orSomeone(user) + " " + msg})
	}
	switch action {
	case "pause":
		if r.Status != Running {
			return Run{}, errors.New("the run isn't running")
		}
		r.Status, r.Note = Paused, "Paused by "+orSomeone(user)+". The current step finishes first."
		ev("info", "paused the run")
	case "continue":
		if r.Status != Paused {
			return Run{}, errors.New("the run isn't paused")
		}
		r.Status, r.Note = Running, ""
		ev("info", "continued the run")
		m.spawn(id)
	case "retry", "skip":
		if r.Status != Attention || i < 0 {
			return Run{}, errors.New("nothing failed")
		}
		nr := &r.Nodes[i]
		for j := range nr.Steps {
			s := &nr.Steps[j]
			if s.Status != Attention {
				continue
			}
			if action == "retry" {
				s.Status, s.Error = Pending, ""
				ev("info", "retried “"+s.Title+"” on "+nr.Name)
			} else {
				s.Status, s.Finished = Skipped, time.Now()
				ev("warn", "skipped “"+s.Title+"” on "+nr.Name)
			}
		}
		nr.Status, r.Status, r.Error, r.Note = Running, Running, "", ""
		m.spawn(id)
	case "skip-node":
		if i < 0 || r.Status == Running {
			return Run{}, errors.New("pause the run first")
		}
		nr := &r.Nodes[i]
		for j := range nr.Steps {
			if s := &nr.Steps[j]; s.Status != Done {
				s.Status = Skipped
			}
		}
		nr.Status, nr.Finished = Skipped, time.Now()
		r.Status, r.Error, r.Note = Running, "", ""
		ev("warn", "skipped the rest of "+nr.Name)
		m.spawn(id)
	case "abort":
		if c := m.cancel[id]; c != nil {
			c()
		}
		r.Status, r.Finished, r.Note = Aborted, time.Now(), ""
		if i >= 0 {
			nr := &r.Nodes[i]
			if nr.Status == Running || nr.Status == Attention {
				nr.Status = Aborted
			}
			for j := range nr.Steps {
				if nr.Steps[j].Status == Running {
					nr.Steps[j].Status, nr.Steps[j].Error = Aborted, "Aborted"
				}
			}
		}
		ev("warn", "aborted the run. VMs stay where they are now.")
	default:
		return Run{}, fmt.Errorf("unknown action %q", action)
	}
	m.save(r)
	return clone(r), nil
}

// with runs f on the run under the lock and saves it.
func (m *Manager) with(id string, f func(r *Run)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.runs[id]; ok {
		f(r)
		m.save(r)
	}
}

// skip ends a step as not needed, with a reason.
type skipReason string

func (s skipReason) Error() string { return string(s) }

func (m *Manager) loop(ctx context.Context, id string) {
	defer func() {
		m.mu.Lock()
		delete(m.looping, id)
		delete(m.cancel, id)
		m.mu.Unlock()
	}()
	for {
		m.mu.Lock()
		r := m.runs[id]
		if r == nil || r.Status != Running || ctx.Err() != nil {
			m.mu.Unlock()
			return
		}
		i := r.Current()
		if i < 0 {
			r.Status, r.Finished = Done, time.Now()
			r.Events = append(r.Events, Event{Time: time.Now(), Level: "ok", Msg: "Maintenance finished"})
			m.save(r)
			m.mu.Unlock()
			return
		}
		nr := &r.Nodes[i]
		var step *Step
		for j := range nr.Steps {
			if nr.Steps[j].Status == Pending {
				step = &nr.Steps[j]
				break
			}
		}
		if step == nil {
			nr.Status, nr.Finished = Done, time.Now()
			r.Events = append(r.Events, Event{Time: time.Now(), Level: "ok", Node: nr.Node, Msg: nr.Name + " is done"})
			if r.Options.PauseBetween && r.Current() >= 0 {
				r.Status = Paused
				r.Note = nr.Name + " is done. Check that everything works, then press Continue for " + r.Nodes[r.Current()].Name + "."
			}
			m.save(r)
			m.mu.Unlock()
			continue
		}
		if nr.Status == Pending {
			nr.Status, nr.Started = Running, time.Now()
			r.Events = append(r.Events, Event{Time: time.Now(), Level: "info", Node: nr.Node, Msg: "Starting " + nr.Name})
		}
		kind, node, mock := step.Kind, nr.Node, nr.Mock
		step.Status, step.Started, step.Finished, step.Error = Running, time.Now(), time.Time{}, ""
		m.save(r)
		m.mu.Unlock()

		err := m.runStep(ctx, id, i, kind, node, mock)

		m.mu.Lock()
		r = m.runs[id]
		nr = &r.Nodes[i]
		step = nr.step(kind)
		if ctx.Err() != nil || r.Status == Aborted {
			m.mu.Unlock()
			return
		}
		step.Finished = time.Now()
		var skip skipReason
		switch {
		case errors.As(err, &skip):
			step.Status, step.Detail = Skipped, string(skip)
		case err != nil:
			step.Status, step.Error = Attention, err.Error()
			nr.Status, r.Status, r.Error = Attention, Attention, fmt.Sprintf("%s: %s failed: %v", nr.Name, step.Title, err)
			r.Events = append(r.Events, Event{Time: time.Now(), Level: "error", Node: node, Msg: step.Title + " failed: " + err.Error()})
		default:
			step.Status, step.Progress = Done, 100
			if step.Detail != "" {
				r.Events = append(r.Events, Event{Time: time.Now(), Level: "ok", Node: node, Msg: step.Detail})
			}
		}
		m.save(r)
		m.mu.Unlock()
	}
}

func (m *Manager) runStep(ctx context.Context, id string, i int, kind, node string, mock bool) error {
	switch kind {
	case StepDrain:
		return m.drain(ctx, id, i, node)
	case StepUpdate:
		return m.update(ctx, id, i, node, mock)
	case StepReboot:
		return m.reboot(ctx, id, i, node, mock)
	case StepWait:
		return m.wait(ctx, id, i, node, mock)
	case StepRestore:
		return m.restore(ctx, id, i, node)
	}
	return fmt.Errorf("unknown step %q", kind)
}

// node runs f on the node run under the lock.
func (m *Manager) node(id string, i int, f func(r *Run, n *NodeRun)) {
	m.with(id, func(r *Run) { f(r, &r.Nodes[i]) })
}

func (m *Manager) stepf(id string, i int, kind string, f func(s *Step)) {
	m.node(id, i, func(_ *Run, n *NodeRun) {
		if s := n.step(kind); s != nil {
			f(s)
		}
	})
}

// log adds lines to a step's log. Each call saves the run, so add many
// lines in one call.
func (m *Manager) log(id string, i int, kind string, lines ...string) {
	m.stepf(id, i, kind, func(s *Step) {
		s.Log = append(s.Log, lines...)
		if len(s.Log) > 300 {
			s.Log = s.Log[len(s.Log)-300:]
		}
	})
}

func (m *Manager) detail(id string, i int, kind, d string) {
	m.stepf(id, i, kind, func(s *Step) { s.Detail = d })
}

func (m *Manager) vm(id string, i, j int, f func(v *VMPlan)) {
	m.node(id, i, func(_ *Run, n *NodeRun) { f(&n.VMs[j]) })
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func gib(b uint64) string { return fmt.Sprintf("%.1f GiB", float64(b)/(1<<30)) }

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func (m *Manager) drain(ctx context.Context, id string, i int, node string) error {
	doms, err := m.c.Domains(ctx, node)
	if err != nil {
		return err
	}
	here := map[string]vd.Domain{}
	for _, d := range doms {
		if active(d.State) {
			here[d.Name] = d
		}
	}
	// VMs started since the plan was made get the default action.
	var plan []VMPlan
	var opts Options
	m.node(id, i, func(r *Run, n *NodeRun) {
		known := map[string]bool{}
		for _, v := range n.VMs {
			known[v.Name] = true
		}
		var extra []vd.Domain
		for name, d := range here {
			if !known[name] {
				extra = append(extra, d)
			}
		}
		sort.Slice(extra, func(a, b int) bool { return extra[a].Name < extra[b].Name })
		for _, d := range extra {
			n.VMs = append(n.VMs, VMPlan{Name: d.Name, State: d.State, MemoryBytes: d.MemoryBytes, VCPUs: d.VCPUs, Action: ActMigrate, Status: Pending})
		}
		plan, opts = append([]VMPlan(nil), n.VMs...), r.Options
	})
	if len(plan) == 0 {
		return skipReason("No VMs were running")
	}

	var all []vd.Node
	var moved, stopped, left int
	for j, vm := range plan {
		if vm.Status == Done || vm.Status == Skipped {
			continue
		}
		d, on := here[vm.Name]
		if !on {
			// Gone already: maybe moved by an earlier, interrupted attempt.
			movedTo := ""
			if vm.Action == ActMigrate && vm.Target != "" {
				if ds, err := m.c.Domains(ctx, vm.Target); err == nil {
					for _, x := range ds {
						if x.Name == vm.Name && active(x.State) {
							movedTo = vm.Target
						}
					}
				}
			}
			m.vm(id, i, j, func(v *VMPlan) {
				v.Status, v.MovedTo, v.Detail = Done, movedTo, "Not running here any more"
			})
			continue
		}
		m.vm(id, i, j, func(v *VMPlan) { v.Status, v.Detail = Running, "" })
		switch vm.Action {
		case ActLeave:
			m.vm(id, i, j, func(v *VMPlan) { v.Status, v.Detail = Skipped, "Left running; it goes down with the reboot" })
			m.log(id, i, StepDrain, vm.Name+": left in place")
			left++
			continue
		case ActShutdown:
			if err := m.shutdown(ctx, id, i, j, node, vm.Name, opts); err != nil {
				m.vm(id, i, j, func(v *VMPlan) { v.Status, v.Detail = Attention, err.Error() })
				return fmt.Errorf("%s: %w", vm.Name, err)
			}
			stopped++
			continue
		}

		// Migrate: re-check the target and the storage now, things may
		// have changed since planning.
		if all == nil {
			if all, err = m.c.Nodes(ctx); err != nil {
				return err
			}
		}
		src := vd.Node{ID: node}
		free := map[string]int64{}
		for _, n := range all {
			if n.ID == node {
				src = n
			}
			free[n.ID] = freeMem(n)
		}
		want := vm.Target
		for _, n := range all {
			if n.ID == want && n.Status != "online" {
				want = ""
			}
		}
		check := VMPlan{Name: vm.Name, MemoryBytes: d.MemoryBytes}
		rules, _ := m.c.Placement(ctx) // where VMs are now
		planMigration(ctx, m.c, src, all, free, m.order(id), m.pos(id, node), &check, want, newPlacer(rules))
		if check.Blocked {
			msg := strings.Join(check.Issues, "; ")
			m.vm(id, i, j, func(v *VMPlan) { v.Status, v.Detail, v.Issues = Attention, msg, check.Issues })
			return fmt.Errorf("%s can't be migrated: %s", vm.Name, msg)
		}
		target := check.Target
		tname := nameOf(all, target)
		m.vm(id, i, j, func(v *VMPlan) {
			v.Target, v.CopyStorage, v.Detail = target, check.CopyStorage, "Migrating to "+tname
		})
		how := "live"
		if check.CopyStorage != "" {
			how += ", copying disks"
		}
		m.log(id, i, StepDrain, fmt.Sprintf("%s (%s): migrating to %s (%s)", vm.Name, gib(d.MemoryBytes), tname, how))
		job, err := m.c.Migrate(ctx, node, vm.Name, vd.MigrateRequest{
			Target: target, Live: d.State == "running", Persistent: true, UndefineSource: true, CopyStorage: check.CopyStorage,
		})
		if err == nil {
			err = m.c.WaitJob(ctx, job.ID, func(jb vd.Job) {
				if jb.Total > 0 {
					p := int(jb.Done * 100 / jb.Total)
					m.vm(id, i, j, func(v *VMPlan) { v.Progress = p })
				}
			})
		}
		if err != nil {
			m.vm(id, i, j, func(v *VMPlan) { v.Status, v.Detail = Attention, err.Error() })
			return fmt.Errorf("migrating %s to %s: %w", vm.Name, tname, err)
		}
		m.vm(id, i, j, func(v *VMPlan) {
			v.Status, v.MovedTo, v.Progress, v.Detail = Done, target, 100, "Now on "+tname
		})
		m.log(id, i, StepDrain, vm.Name+": now on "+tname)
		moved++
		all = nil // memory changed
	}
	var parts []string
	if moved > 0 {
		parts = append(parts, "moved "+plural(moved, "VM", "VMs"))
	}
	if stopped > 0 {
		parts = append(parts, "shut down "+plural(stopped, "VM", "VMs"))
	}
	if left > 0 {
		parts = append(parts, "left "+plural(left, "VM", "VMs"))
	}
	if len(parts) == 0 {
		parts = []string{"no VMs left to move"}
	}
	s := strings.Join(parts, ", ")
	m.detail(id, i, StepDrain, strings.ToUpper(s[:1])+s[1:])
	return nil
}

func nameOf(all []vd.Node, id string) string {
	for _, n := range all {
		if n.ID == id && n.Name != "" {
			return n.Name
		}
	}
	return id
}

func (m *Manager) order(id string) map[string]int {
	m.mu.Lock()
	defer m.mu.Unlock()
	o := map[string]int{}
	if r := m.runs[id]; r != nil {
		for k, n := range r.Nodes {
			if n.Status != Done && n.Status != Skipped {
				o[n.Node] = k
			}
		}
	}
	return o
}

func (m *Manager) pos(id, node string) int { return m.order(id)[node] }

func (m *Manager) shutdown(ctx context.Context, id string, i, j int, node, name string, opts Options) error {
	m.log(id, i, StepDrain, name+": shutting down")
	m.vm(id, i, j, func(v *VMPlan) { v.Detail = "Shutting down" })
	if err := m.c.DomainAction(ctx, node, name, "shutdown"); err != nil {
		return err
	}
	deadline := time.Now().Add(time.Duration(opts.ShutdownTimeout) * time.Second)
	for {
		ds, err := m.c.Domains(ctx, node)
		if err == nil {
			off := true
			for _, d := range ds {
				if d.Name == name && active(d.State) {
					off = false
				}
			}
			if off {
				m.vm(id, i, j, func(v *VMPlan) { v.Status, v.Stopped, v.Detail = Done, true, "Shut down" })
				m.log(id, i, StepDrain, name+": shut down")
				return nil
			}
		}
		if time.Now().After(deadline) {
			if !opts.ForceOff {
				return fmt.Errorf("didn't shut down within %ds (is the guest agent or ACPI working?)", opts.ShutdownTimeout)
			}
			m.log(id, i, StepDrain, name+": didn't shut down in time, turning it off")
			if err := m.c.DomainAction(ctx, node, name, "forceoff"); err != nil {
				return err
			}
			m.vm(id, i, j, func(v *VMPlan) { v.Status, v.Stopped, v.Detail = Done, true, "Turned off (didn't shut down in time)" })
			return nil
		}
		if err := sleep(ctx, m.Poll); err != nil {
			return err
		}
	}
}

func (m *Manager) update(ctx context.Context, id string, i int, node string, mock bool) error {
	var opts Options
	m.with(id, func(r *Run) { opts = r.Options })
	before, ok := m.u.Get(node)
	if !ok || before.Checked.IsZero() || before.Error != "" {
		m.detail(id, i, StepUpdate, "Checking for updates")
		st, err := m.u.Check(ctx, node, mock)
		if err != nil {
			return err
		}
		before.Status = st
	}
	count := len(before.Packages)
	if opts.SecurityOnly {
		count = before.Security
	}
	if count == 0 {
		m.node(id, i, func(_ *Run, n *NodeRun) { n.RebootRequired, n.Kernel = before.RebootRequired, before.Kernel })
		return skipReason("Already up to date")
	}
	what := plural(count, "update", "updates")
	if opts.SecurityOnly {
		what = plural(count, "security update", "security updates")
	}
	m.detail(id, i, StepUpdate, "Installing "+what)
	done := 0
	out, err := m.u.Apply(ctx, node, mock, opts.SecurityOnly, func(line string) {
		done++
		p := min(99, done*100/max(count, 1))
		m.stepf(id, i, StepUpdate, func(s *Step) { s.Progress = p })
		m.log(id, i, StepUpdate, line)
	})
	if !mock {
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		if len(lines) > 200 {
			lines = lines[len(lines)-200:]
		}
		lines = slices.DeleteFunc(lines, func(l string) bool { return l == "" })
		m.log(id, i, StepUpdate, lines...)
	}
	if err != nil {
		return err
	}
	after, _ := m.u.Get(node)
	m.node(id, i, func(_ *Run, n *NodeRun) {
		n.RebootRequired = after.RebootRequired
		n.Updates, n.Security = len(after.Packages), after.Security
	})
	m.detail(id, i, StepUpdate, "Installed "+what)
	return nil
}

func (m *Manager) reboot(ctx context.Context, id string, i int, node string, mock bool) error {
	var opts Options
	var nr NodeRun
	m.node(id, i, func(r *Run, n *NodeRun) { opts, nr = r.Options, *n })
	if opts.Reboot == "never" {
		return skipReason("Reboots are turned off for this run")
	}
	if opts.Reboot == "required" && !nr.RebootRequired {
		return skipReason("No reboot needed")
	}
	if !nr.BootRequested.IsZero() && !mock {
		// Resumed after an interruption: did it reboot already?
		if n, err := m.c.Node(ctx, node); err == nil && n.Status == "online" && n.Uptime > 0 &&
			n.Uptime < time.Since(nr.BootRequested).Seconds() {
			m.node(id, i, func(_ *Run, n *NodeRun) { n.Rebooted = true })
			m.detail(id, i, StepReboot, "Rebooted")
			return nil
		}
	}
	now := time.Now()
	m.node(id, i, func(_ *Run, n *NodeRun) { n.BootRequested, n.Rebooted = now, true })
	if mock {
		m.detail(id, i, StepReboot, "Reboot requested (simulated)")
		return nil
	}
	err := m.c.Power(ctx, node, "reboot")
	if err != nil {
		// The SSH connection often drops before the command returns. If the
		// node goes away, the reboot happened.
		m.log(id, i, StepReboot, "virtdock reported: "+err.Error()+"; checking whether the node went down")
		deadline := time.Now().Add(90 * time.Second)
		for time.Now().Before(deadline) {
			n, nerr := m.c.Node(ctx, node)
			if nerr == nil && (n.Status != "online" || (n.Uptime > 0 && n.Uptime < time.Since(now).Seconds())) {
				err = nil
				break
			}
			if serr := sleep(ctx, m.Poll); serr != nil {
				return serr
			}
		}
		if err != nil {
			m.node(id, i, func(_ *Run, n *NodeRun) { n.BootRequested, n.Rebooted = time.Time{}, false })
			return err
		}
	}
	m.detail(id, i, StepReboot, "Reboot requested")
	return nil
}

func (m *Manager) wait(ctx context.Context, id string, i int, node string, mock bool) error {
	var opts Options
	var nr NodeRun
	m.node(id, i, func(r *Run, n *NodeRun) { opts, nr = r.Options, *n })
	if !nr.Rebooted {
		return skipReason("Didn't reboot")
	}
	if mock {
		m.detail(id, i, StepWait, "Booting (simulated)")
		if err := sleep(ctx, time.Until(nr.BootRequested.Add(m.SimBoot))); err != nil {
			return err
		}
		if m.sim != nil {
			m.sim.Reboot(node)
		}
	} else {
		deadline := nr.BootRequested.Add(time.Duration(opts.BootTimeout) * time.Second)
		wentDown := false
		for {
			n, err := m.c.Node(ctx, node)
			if err == nil {
				if n.Status != "online" && !wentDown {
					wentDown = true
					m.log(id, i, StepWait, "Node went "+n.Status)
					m.detail(id, i, StepWait, "Waiting for it to come back")
				}
				if n.Status == "online" && n.Uptime > 0 && n.Uptime < time.Since(nr.BootRequested).Seconds() {
					m.log(id, i, StepWait, "Node is online again")
					break
				}
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("not back online after %s; check the node's console", time.Duration(opts.BootTimeout)*time.Second)
			}
			el := time.Since(nr.BootRequested).Round(time.Second)
			p := min(95, int(el*100/(3*time.Minute)))
			m.stepf(id, i, StepWait, func(s *Step) { s.Progress = p })
			if err := sleep(ctx, m.Poll); err != nil {
				return err
			}
		}
		m.detail(id, i, StepWait, "Online again, letting libvirt settle")
		if err := sleep(ctx, m.Settle); err != nil {
			return err
		}
	}
	took := time.Since(nr.BootRequested).Round(time.Second)
	st, err := m.u.Check(ctx, node, mock)
	msg := "Back after " + took.String()
	if err == nil {
		msg += ", running kernel " + st.Kernel
		m.node(id, i, func(_ *Run, n *NodeRun) {
			n.NewKernel, n.RebootRequired = st.Kernel, st.RebootRequired
			n.Updates, n.Security = len(st.Packages), st.Security
		})
	}
	m.detail(id, i, StepWait, msg)
	return nil
}

func (m *Manager) restore(ctx context.Context, id string, i int, node string) error {
	var opts Options
	var vms []VMPlan
	m.node(id, i, func(r *Run, n *NodeRun) { opts, vms = r.Options, append([]VMPlan(nil), n.VMs...) })
	var started, returned, failed int
	var errs []string
	for j, vm := range vms {
		switch {
		case vm.Stopped:
			m.log(id, i, StepRestore, vm.Name+": starting")
			if err := m.c.DomainAction(ctx, node, vm.Name, "start"); err != nil && !strings.Contains(err.Error(), "already running") {
				failed++
				errs = append(errs, vm.Name+": "+err.Error())
				continue
			}
			m.vm(id, i, j, func(v *VMPlan) { v.Stopped, v.Detail = false, "Started again" })
			started++
		case vm.MovedTo != "" && opts.ReturnVMs && !vm.Returned:
			ds, err := m.c.Domains(ctx, vm.MovedTo)
			if err != nil {
				failed++
				errs = append(errs, vm.Name+": "+err.Error())
				continue
			}
			var cur *vd.Domain
			for k := range ds {
				if ds[k].Name == vm.Name {
					cur = &ds[k]
				}
			}
			if cur == nil || !active(cur.State) {
				m.vm(id, i, j, func(v *VMPlan) { v.Detail = "No longer running where it was moved; left alone" })
				continue
			}
			p, err := m.c.MigratePlan(ctx, vm.MovedTo, vm.Name, node)
			if err == nil {
				for _, is := range p.Issues {
					if is.Level == "error" {
						err = errors.New(is.Msg)
					}
				}
			}
			if err != nil {
				failed++
				errs = append(errs, vm.Name+": "+err.Error())
				continue
			}
			m.log(id, i, StepRestore, vm.Name+": migrating back")
			m.vm(id, i, j, func(v *VMPlan) { v.Status, v.Progress, v.Detail = Running, 0, "Migrating back" })
			job, err := m.c.Migrate(ctx, vm.MovedTo, vm.Name, vd.MigrateRequest{
				Target: node, Live: cur.State == "running", Persistent: true, UndefineSource: true, CopyStorage: p.Suggested,
			})
			if err == nil {
				err = m.c.WaitJob(ctx, job.ID, func(jb vd.Job) {
					if jb.Total > 0 {
						pr := int(jb.Done * 100 / jb.Total)
						m.vm(id, i, j, func(v *VMPlan) { v.Progress = pr })
					}
				})
			}
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				failed++
				errs = append(errs, vm.Name+": "+err.Error())
				m.vm(id, i, j, func(v *VMPlan) { v.Status, v.Detail = Attention, err.Error() })
				continue
			}
			m.vm(id, i, j, func(v *VMPlan) { v.Status, v.Returned, v.Progress, v.Detail = Done, true, 100, "Back home" })
			returned++
		}
	}
	if failed > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	if started+returned == 0 {
		return skipReason("Nothing to bring back")
	}
	var parts []string
	if started > 0 {
		parts = append(parts, "started "+plural(started, "VM", "VMs"))
	}
	if returned > 0 {
		parts = append(parts, "moved back "+plural(returned, "VM", "VMs"))
	}
	s := strings.Join(parts, ", ")
	m.detail(id, i, StepRestore, strings.ToUpper(s[:1])+s[1:])
	return nil
}
