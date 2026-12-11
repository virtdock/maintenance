package updates

import (
	"context"
	"sort"
	"sync"
	"time"
)

// Result is the last check of one node.
type Result struct {
	Status
	Error    string `json:"error,omitempty"`
	Checking bool   `json:"checking,omitempty"`
}

// Service checks and applies updates, and remembers the last result per
// node. Mock nodes are served by the simulator.
type Service struct {
	x   Execer
	Sim *Simulator

	mu   sync.Mutex
	last map[string]*Result
}

func NewService(x Execer) *Service {
	return &Service{x: x, Sim: NewSimulator(), last: map[string]*Result{}}
}

func (s *Service) entry(node string) *Result {
	r := s.last[node]
	if r == nil {
		r = &Result{Status: Status{Node: node, Packages: []Package{}}}
		s.last[node] = r
	}
	return r
}

// Check checks one node and stores the result.
func (s *Service) Check(ctx context.Context, node string, mock bool) (Status, error) {
	s.mu.Lock()
	s.entry(node).Checking = true
	s.mu.Unlock()

	var st Status
	var err error
	if mock {
		time.Sleep(2 * s.Sim.Delay) // feels like a real check in the UI
		st = s.Sim.Check(node)
	} else {
		st, err = Check(ctx, s.x, node)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.entry(node)
	r.Checking = false
	if err != nil {
		r.Error = err.Error()
		r.Checked = time.Now()
		return st, err
	}
	r.Status, r.Error = st, ""
	return st, nil
}

// Apply installs updates on a node, then re-checks it.
func (s *Service) Apply(ctx context.Context, node string, mock, securityOnly bool, progress func(string)) (string, error) {
	var out string
	var err error
	if mock {
		out = s.Sim.Apply(node, progress)
	} else {
		s.mu.Lock()
		pkgs := s.entry(node).Packages
		s.mu.Unlock()
		if securityOnly && len(pkgs) == 0 {
			// Unknown which packages are security updates: check first.
			st, cerr := Check(ctx, s.x, node)
			if cerr != nil {
				return "", cerr
			}
			pkgs = st.Packages
		}
		out, err = Apply(ctx, s.x, node, securityOnly, pkgs)
	}
	if err == nil {
		_, _ = s.Check(ctx, node, mock)
	}
	return out, err
}

// Get returns the last result for a node.
func (s *Service) Get(node string) (Result, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.last[node]
	if !ok {
		return Result{}, false
	}
	return *r, true
}

// All returns the last result of every node checked.
func (s *Service) All() []Result {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Result, 0, len(s.last))
	for _, r := range s.last {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Node < out[j].Node })
	return out
}

// Forget drops nodes that no longer exist.
func (s *Service) Forget(keep map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.last {
		if !keep[id] {
			delete(s.last, id)
		}
	}
}
