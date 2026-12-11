package updates

import (
	"fmt"
	"hash/fnv"
	"strings"
	"sync"
	"time"
)

// Simulator fakes updates for virtdock's mock nodes, so the plugin can be
// tried out (and demoed) without real hosts.
type Simulator struct {
	// Delay paces the fake work so progress is visible in the UI.
	Delay time.Duration

	mu      sync.Mutex
	applied map[string]time.Time // node -> when updates were installed
	booted  map[string]time.Time // node -> last simulated reboot
}

func NewSimulator() *Simulator {
	return &Simulator{Delay: 400 * time.Millisecond, applied: map[string]time.Time{}, booted: map[string]time.Time{}}
}

var simPackages = []Package{
	{Name: "linux-image-amd64", From: "6.12.38-1", To: "6.12.41-1", Repo: "stable-security", Security: true},
	{Name: "openssl", From: "3.5.1-1", To: "3.5.1-1+deb13u1", Repo: "stable-security", Security: true},
	{Name: "libvirt-daemon", From: "11.3.0-3", To: "11.3.0-3+deb13u2", Repo: "stable-updates"},
	{Name: "qemu-system-x86", From: "1:10.0.2+ds-2", To: "1:10.0.3+ds-1", Repo: "stable-updates"},
	{Name: "openssh-server", From: "1:10.0p1-7", To: "1:10.0p1-7+deb13u1", Repo: "stable-security", Security: true},
	{Name: "systemd", From: "257.7-1", To: "257.8-1", Repo: "stable-updates"},
	{Name: "curl", From: "8.14.1-2", To: "8.14.1-2+deb13u1", Repo: "stable-security", Security: true},
	{Name: "tzdata", From: "2025b-4", To: "2025c-0+deb13u1", Repo: "stable-updates"},
	{Name: "bash", From: "5.2.37-2", To: "5.2.37-2+b1", Repo: "stable"},
	{Name: "vim-tiny", From: "2:9.1.1230-2", To: "2:9.1.1230-2+deb13u1", Repo: "stable"},
}

// Check returns made-up but stable updates for a node: each node gets its
// own subset, so the overview looks like a real cluster.
func (s *Simulator) Check(node string) Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Status{Node: node, OS: "Debian GNU/Linux 13 (trixie)", Manager: "simulated", Kernel: "6.12.38-amd64",
		CanApply: true, CanReboot: true, Simulated: true, Checked: time.Now(), Packages: []Package{}}
	if applied, ok := s.applied[node]; ok {
		if b := s.booted[node]; b.Before(applied) {
			st.RebootRequired, st.RebootReason = true, "Needed by linux-image-amd64"
		} else {
			st.Kernel = "6.12.41-amd64"
		}
		return st
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(node))
	n := h.Sum32()
	for i, p := range simPackages {
		if n>>(i%32)&1 == 1 || i < 2 {
			st.Packages = append(st.Packages, p)
		}
	}
	if n%3 == 0 {
		st.Packages = st.Packages[1:] // no kernel update on every third node
	}
	for _, p := range st.Packages {
		if p.Security {
			st.Security++
		}
	}
	return st
}

// Apply pretends to install updates, taking a few seconds.
func (s *Simulator) Apply(node string, progress func(string)) string {
	st := s.Check(node)
	var b strings.Builder
	for _, p := range st.Packages {
		line := fmt.Sprintf("Setting up %s (%s) ...", p.Name, p.To)
		b.WriteString(line + "\n")
		if progress != nil {
			progress(line)
		}
		time.Sleep(s.Delay)
	}
	s.mu.Lock()
	s.applied[node] = time.Now()
	s.mu.Unlock()
	return b.String()
}

// Reboot records a simulated reboot.
func (s *Simulator) Reboot(node string) {
	s.mu.Lock()
	s.booted[node] = time.Now()
	s.mu.Unlock()
}
