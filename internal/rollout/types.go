// Package rollout runs rolling maintenance: one node at a time, its VMs are
// moved away (or shut down), updates are installed, the node is rebooted and
// the VMs are brought back.
package rollout

import (
	"time"
)

// Options of a run.
type Options struct {
	// SecurityOnly installs only security updates.
	SecurityOnly bool `json:"securityOnly"`
	// Reboot: "required" (only when the node asks for it), "always", "never".
	Reboot string `json:"reboot"`
	// ReturnVMs moves migrated VMs back once their node is done.
	ReturnVMs bool `json:"returnVMs"`
	// PauseBetween waits for a click on Continue after each node.
	PauseBetween bool `json:"pauseBetween"`
	// ForceOff turns VMs off hard when they don't shut down in time.
	ForceOff bool `json:"forceOff"`
	// ShutdownTimeout in seconds for a VM to shut down (default 180).
	ShutdownTimeout int `json:"shutdownTimeout"`
	// BootTimeout in seconds for a node to come back (default 900).
	BootTimeout int `json:"bootTimeout"`
}

func (o *Options) normalize() {
	switch o.Reboot {
	case "always", "never", "required":
	default:
		o.Reboot = "required"
	}
	if o.ShutdownTimeout <= 0 {
		o.ShutdownTimeout = 180
	}
	if o.BootTimeout <= 0 {
		o.BootTimeout = 900
	}
}

// Run states.
const (
	Planned   = "planned"
	Pending   = "pending"
	Running   = "running"
	Paused    = "paused"  // waiting for Continue (between nodes, or asked to pause)
	Attention = "failed"  // a step failed: retry, skip or abort
	Done      = "done"    // every node finished
	Aborted   = "aborted" // stopped by a user
	Skipped   = "skipped"
)

// VM actions while draining a node.
const (
	ActMigrate  = "migrate"
	ActShutdown = "shutdown"
	ActLeave    = "leave"
)

// Step kinds, in order.
const (
	StepDrain   = "drain"
	StepUpdate  = "update"
	StepReboot  = "reboot"
	StepWait    = "wait"
	StepRestore = "restore"
)

var stepKinds = []string{StepDrain, StepUpdate, StepReboot, StepWait, StepRestore}

var stepTitles = map[string]string{
	StepDrain:   "Move VMs away",
	StepUpdate:  "Install updates",
	StepReboot:  "Reboot",
	StepWait:    "Wait for the node",
	StepRestore: "Bring VMs back",
}

type Step struct {
	Kind     string    `json:"kind"`
	Title    string    `json:"title"`
	Status   string    `json:"status"`
	Detail   string    `json:"detail,omitempty"`
	Error    string    `json:"error,omitempty"`
	Started  time.Time `json:"started,omitzero"`
	Finished time.Time `json:"finished,omitzero"`
	Log      []string  `json:"log,omitempty"`
	// Progress 0-100 when known.
	Progress int `json:"progress,omitempty"`
}

// VMPlan says what happens to one VM while its node is maintained.
type VMPlan struct {
	Name        string   `json:"name"`
	State       string   `json:"state"`
	MemoryBytes uint64   `json:"memoryBytes"`
	VCPUs       int      `json:"vcpus"`
	Action      string   `json:"action"`
	Target      string   `json:"target,omitempty"`
	CopyStorage string   `json:"copyStorage,omitempty"`
	Issues      []string `json:"issues,omitempty"`
	// Blocked: migration isn't possible (e.g. no target with room).
	Blocked bool `json:"blocked,omitempty"`

	// Filled in while running.
	Status   string `json:"status,omitempty"`
	Detail   string `json:"detail,omitempty"`
	MovedTo  string `json:"movedTo,omitempty"`
	Stopped  bool   `json:"stopped,omitempty"`
	Returned bool   `json:"returned,omitempty"`
	Progress int    `json:"progress,omitempty"`
}

type NodeRun struct {
	Node   string `json:"node"`
	Name   string `json:"name"`
	Mock   bool   `json:"mock,omitempty"`
	Status string `json:"status"`
	// What the last check found.
	Updates        int    `json:"updates"`
	Security       int    `json:"security"`
	RebootRequired bool   `json:"rebootRequired"`
	Kernel         string `json:"kernel,omitempty"`
	NewKernel      string `json:"newKernel,omitempty"`
	Rebooted       bool   `json:"rebooted,omitempty"`

	VMs      []VMPlan  `json:"vms"`
	Steps    []Step    `json:"steps"`
	Issues   []Issue   `json:"issues,omitempty"`
	Started  time.Time `json:"started,omitzero"`
	Finished time.Time `json:"finished,omitzero"`
	// bootRequested is when the reboot was asked for; uptime below the time
	// since then means the node rebooted.
	BootRequested time.Time `json:"bootRequested,omitzero"`
}

type Issue struct {
	Level string `json:"level"` // error, warn, info
	Msg   string `json:"msg"`
}

type Event struct {
	Time  time.Time `json:"time"`
	Level string    `json:"level"` // info, ok, warn, error
	Node  string    `json:"node,omitempty"`
	Msg   string    `json:"msg"`
}

type Run struct {
	ID        string    `json:"id"`
	Status    string    `json:"status"`
	Options   Options   `json:"options"`
	Nodes     []NodeRun `json:"nodes"`
	Created   time.Time `json:"created"`
	CreatedBy string    `json:"createdBy,omitempty"`
	Started   time.Time `json:"started,omitzero"`
	Finished  time.Time `json:"finished,omitzero"`
	Error     string    `json:"error,omitempty"`
	// Note explains why the run is paused (e.g. interrupted by a restart).
	Note   string  `json:"note,omitempty"`
	Events []Event `json:"events"`
	// Issues found while planning; an error-level issue blocks starting.
	Issues []Issue `json:"issues,omitempty"`
}

// Active reports whether the run still has work to do.
func (r *Run) Active() bool {
	switch r.Status {
	case Pending, Running, Paused, Attention:
		return true
	}
	return false
}

// Current returns the node being worked on, or -1.
func (r *Run) Current() int {
	for i := range r.Nodes {
		switch r.Nodes[i].Status {
		case Done, Skipped:
			continue
		}
		return i
	}
	return -1
}

func newSteps() []Step {
	s := make([]Step, len(stepKinds))
	for i, k := range stepKinds {
		s[i] = Step{Kind: k, Title: stepTitles[k], Status: Pending}
	}
	return s
}

func (n *NodeRun) step(kind string) *Step {
	for i := range n.Steps {
		if n.Steps[i].Kind == kind {
			return &n.Steps[i]
		}
	}
	return nil
}
