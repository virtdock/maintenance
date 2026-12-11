// Package updates finds and installs package updates on a node, through
// commands run over virtdock's SSH connection. It knows apt (Debian, Ubuntu)
// and dnf (Fedora, RHEL and relatives).
package updates

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Execer runs a shell command on a node.
type Execer interface {
	Exec(ctx context.Context, node, cmd string, timeout time.Duration) (string, error)
}

type Package struct {
	Name     string `json:"name"`
	From     string `json:"from,omitempty"`
	To       string `json:"to"`
	Repo     string `json:"repo,omitempty"`
	Security bool   `json:"security,omitempty"`
}

// Status is what a node has pending.
type Status struct {
	Node     string    `json:"node"`
	OS       string    `json:"os,omitempty"`
	Manager  string    `json:"manager,omitempty"` // apt, dnf, simulated
	Kernel   string    `json:"kernel,omitempty"`
	Packages []Package `json:"packages"`
	Security int       `json:"security"`
	// RebootRequired: something installed only takes effect after a reboot
	// (usually a new kernel).
	RebootRequired bool   `json:"rebootRequired"`
	RebootReason   string `json:"rebootReason,omitempty"`
	// CanApply: the SSH user may install updates (root or sudo).
	CanApply  bool   `json:"canApply"`
	CanReboot bool   `json:"canReboot"`
	Hint      string `json:"hint,omitempty"`
	// Stale: the package lists couldn't be refreshed (no sudo), so the list
	// may be out of date.
	Stale     bool      `json:"stale,omitempty"`
	Simulated bool      `json:"simulated,omitempty"`
	Checked   time.Time `json:"checked,omitzero"`
}

type probe struct {
	os, kernel, pm, user string
	root, sudo           bool
	sudoReboot           bool
}

const probeCmd = `. /etc/os-release 2>/dev/null; echo "os=${PRETTY_NAME:-$ID}"
echo "kernel=$(uname -r)"
echo "user=$(id -un)"
[ "$(id -u)" = 0 ] && echo root=1
for c in apt-get dnf; do
  p=$(command -v $c 2>/dev/null) || continue
  echo pm=$c
  sudo -n -l "$p" >/dev/null 2>&1 && echo sudo=1
  break
done
s=$(command -v systemctl 2>/dev/null) && sudo -n -l "$s" reboot >/dev/null 2>&1 && echo sudoreboot=1
true`

func runProbe(ctx context.Context, x Execer, node string) (probe, error) {
	out, err := x.Exec(ctx, node, probeCmd, 30*time.Second)
	if err != nil && out == "" {
		return probe{}, err
	}
	var p probe
	for _, l := range strings.Split(out, "\n") {
		k, v, _ := strings.Cut(strings.TrimSpace(l), "=")
		switch k {
		case "os":
			p.os = v
		case "kernel":
			p.kernel = v
		case "user":
			p.user = v
		case "pm":
			p.pm = v
		case "root":
			p.root = true
		case "sudo":
			p.sudo = true
		case "sudoreboot":
			p.sudoReboot = true
		}
	}
	return p, nil
}

func (p probe) privileged() bool { return p.root || p.sudo }

// sudo prefixes a command for the node's user.
func (p probe) asRoot(cmd string) string {
	if p.root {
		return cmd
	}
	return "sudo -n " + cmd
}

// Hint explains how to let the SSH user install updates and reboot.
func Hint(pm, user string) string {
	if user == "" || !safeUser.MatchString(user) {
		user = "<ssh-user>"
	}
	file := "Allow " + user + " to install updates and reboot without a password, in /etc/sudoers.d/virtdock-maintenance (edit with: sudo visudo -f /etc/sudoers.d/virtdock-maintenance):\n"
	switch pm {
	case "apt-get", "apt":
		return file + user + " ALL=(root) NOPASSWD:SETENV: /usr/bin/apt-get, /usr/bin/systemctl reboot"
	case "dnf":
		return file + user + " ALL=(root) NOPASSWD: /usr/bin/dnf, /usr/bin/systemctl reboot"
	}
	return ""
}

var safeUser = regexp.MustCompile(`^[a-z_][a-z0-9_.-]{0,31}$`)

// Check finds the pending updates on a node.
func Check(ctx context.Context, x Execer, node string) (Status, error) {
	p, err := runProbe(ctx, x, node)
	if err != nil {
		return Status{Node: node}, err
	}
	st := Status{Node: node, OS: p.os, Kernel: p.kernel, CanApply: p.privileged(), CanReboot: p.root || p.sudoReboot, Checked: time.Now()}
	switch p.pm {
	case "apt-get":
		st.Manager = "apt"
		err = checkApt(ctx, x, node, p, &st)
	case "dnf":
		st.Manager = "dnf"
		err = checkDnf(ctx, x, node, p, &st)
	default:
		return st, errors.New("no supported package manager (apt or dnf) on this node")
	}
	if !st.CanApply || !st.CanReboot {
		st.Hint = Hint(p.pm, p.user)
	}
	sort.Slice(st.Packages, func(i, j int) bool {
		if st.Packages[i].Security != st.Packages[j].Security {
			return st.Packages[i].Security
		}
		return st.Packages[i].Name < st.Packages[j].Name
	})
	st.Security = 0
	for _, pk := range st.Packages {
		if pk.Security {
			st.Security++
		}
	}
	if st.Packages == nil {
		st.Packages = []Package{}
	}
	return st, err
}

func checkApt(ctx context.Context, x Execer, node string, p probe, st *Status) error {
	var b strings.Builder
	if p.privileged() {
		b.WriteString(p.asRoot("apt-get update -qq") + " >/dev/null 2>&1 || echo __STALE\n")
	} else {
		b.WriteString("echo __STALE\n")
	}
	b.WriteString("echo __LIST; apt list --upgradable 2>/dev/null\n")
	b.WriteString("echo __REBOOT; [ -f /var/run/reboot-required ] && { echo yes; cat /var/run/reboot-required.pkgs 2>/dev/null; }; true")
	out, err := x.Exec(ctx, node, b.String(), 10*time.Minute)
	if err != nil && !strings.Contains(out, "__LIST") {
		return err
	}
	list, reboot := section(out, "__LIST", "__REBOOT"), section(out, "__REBOOT", "")
	st.Stale = strings.Contains(out, "__STALE")
	st.Packages = parseAptList(list)
	if lines := nonEmpty(reboot); len(lines) > 0 && lines[0] == "yes" {
		st.RebootRequired = true
		if len(lines) > 1 {
			st.RebootReason = "Needed by " + strings.Join(uniq(lines[1:]), ", ")
		} else {
			st.RebootReason = "The system asks for a reboot"
		}
	}
	return nil
}

var aptLine = regexp.MustCompile(`^(\S+?)/(\S+)\s+(\S+)\s+\S+(?:\s+\[upgradable from: ([^\]]+)\])?`)

func parseAptList(out string) []Package {
	var pk []Package
	for _, l := range strings.Split(out, "\n") {
		m := aptLine.FindStringSubmatch(strings.TrimSpace(l))
		if m == nil {
			continue
		}
		repo := m[2]
		pk = append(pk, Package{Name: m[1], To: m[3], From: m[4], Repo: repo, Security: strings.Contains(repo, "security")})
	}
	return pk
}

func checkDnf(ctx context.Context, x Execer, node string, p probe, st *Status) error {
	dnf := "dnf"
	if p.privileged() {
		dnf = p.asRoot("dnf")
	} else {
		st.Stale = true
	}
	cmd := dnf + ` -q check-update --refresh 2>/dev/null; echo "__RC=$?"
echo __SEC; ` + dnf + ` -q updateinfo list --security 2>/dev/null || ` + dnf + ` -q advisory list --security 2>/dev/null
echo __CUR; rpm -qa --qf '%{NAME} %{VERSION}-%{RELEASE}\n' 2>/dev/null
echo __REBOOT; dnf -q needs-restarting -r >/dev/null 2>&1; echo "rc=$?"; echo "newest=$(rpm -q --last kernel-core 2>/dev/null | head -1 | awk '{print $1}')"; true`
	out, err := x.Exec(ctx, node, cmd, 15*time.Minute)
	if err != nil && !strings.Contains(out, "__RC=") {
		return err
	}
	head, _, _ := strings.Cut(out, "__SEC")
	if rc := regexp.MustCompile(`__RC=(\d+)`).FindStringSubmatch(head); rc != nil && rc[1] == "1" {
		return errors.New("dnf check-update failed (are the repositories reachable?)")
	}
	st.Packages = parseDnfCheck(head)
	sec := parseDnfSecurity(section(out, "__SEC", "__CUR"))
	cur := map[string]string{}
	for _, l := range nonEmpty(section(out, "__CUR", "__REBOOT")) {
		if n, v, ok := strings.Cut(l, " "); ok {
			cur[n] = v
		}
	}
	for i := range st.Packages {
		st.Packages[i].From = cur[st.Packages[i].Name]
		st.Packages[i].Security = sec[st.Packages[i].Name]
	}
	reboot := map[string]string{}
	for _, l := range nonEmpty(section(out, "__REBOOT", "")) {
		if k, v, ok := strings.Cut(l, "="); ok {
			reboot[k] = v
		}
	}
	switch {
	case reboot["rc"] == "1":
		st.RebootRequired, st.RebootReason = true, "Core libraries or the kernel were updated since the last boot"
	case reboot["newest"] != "" && p.kernel != "" && strings.TrimPrefix(reboot["newest"], "kernel-core-") != p.kernel:
		st.RebootRequired, st.RebootReason = true, "A newer kernel is installed ("+strings.TrimPrefix(reboot["newest"], "kernel-core-")+")"
	}
	return nil
}

func parseDnfCheck(out string) []Package {
	var pk []Package
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "Obsoleting") || strings.HasPrefix(l, "__RC=") {
			break
		}
		f := strings.Fields(l)
		if len(f) != 3 || !strings.Contains(f[0], ".") || strings.HasPrefix(l, " ") {
			continue
		}
		name := f[0][:strings.LastIndex(f[0], ".")]
		pk = append(pk, Package{Name: name, To: f[1], Repo: f[2]})
	}
	return pk
}

// rpmNEVRA matches name-version-release.arch and captures the name.
var rpmNEVRA = regexp.MustCompile(`^(.+)-[^-]+-[^-]+\.(x86_64|aarch64|noarch|i686|ppc64le|s390x)$`)

func parseDnfSecurity(out string) map[string]bool {
	sec := map[string]bool{}
	for _, l := range strings.Split(out, "\n") {
		for _, f := range strings.Fields(l) {
			if m := rpmNEVRA.FindStringSubmatch(f); m != nil {
				sec[m[1]] = true
			}
		}
	}
	return sec
}

// Apply installs updates: all of them, or only the security updates. It
// returns the package manager's output.
func Apply(ctx context.Context, x Execer, node string, securityOnly bool, pkgs []Package) (string, error) {
	p, err := runProbe(ctx, x, node)
	if err != nil {
		return "", err
	}
	if !p.privileged() {
		return "", errors.New("the SSH user may not install updates. " + Hint(p.pm, p.user))
	}
	var cmd string
	switch p.pm {
	case "apt-get":
		opts := "-y -q -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold"
		what := "upgrade --with-new-pkgs"
		if securityOnly {
			var names []string
			for _, pk := range pkgs {
				if pk.Security && safePkg.MatchString(pk.Name) {
					names = append(names, pk.Name)
				}
			}
			if len(names) == 0 {
				return "No security updates to install.", nil
			}
			what = "install --only-upgrade " + strings.Join(names, " ")
		}
		cmd = p.asRoot("DEBIAN_FRONTEND=noninteractive apt-get "+opts+" "+what) + ` 2>&1; echo "__RC=$?"`
	case "dnf":
		sec := ""
		if securityOnly {
			sec = " --security"
		}
		cmd = p.asRoot("dnf -y upgrade"+sec) + ` 2>&1; echo "__RC=$?"`
	default:
		return "", errors.New("no supported package manager on this node")
	}
	out, err := x.Exec(ctx, node, cmd, 90*time.Minute)
	if err != nil && !strings.Contains(out, "__RC=") {
		return out, err
	}
	body, rcs, _ := strings.Cut(out, "__RC=")
	rc, _ := strconv.Atoi(strings.TrimSpace(rcs))
	if rc != 0 {
		if strings.Contains(body, "not allowed to set") || strings.Contains(body, "SETENV") {
			return body, errors.New("sudo doesn't allow setting DEBIAN_FRONTEND; add SETENV to the sudoers rule. " + Hint(p.pm, p.user))
		}
		return body, fmt.Errorf("the package manager exited with code %d", rc)
	}
	return body, nil
}

var safePkg = regexp.MustCompile(`^[a-z0-9][a-z0-9+.:_-]*$`)

// section returns the text between the marker lines from and to.
func section(out, from, to string) string {
	_, after, ok := strings.Cut(out, from)
	if !ok {
		return ""
	}
	if to != "" {
		after, _, _ = strings.Cut(after, to)
	}
	return after
}

func nonEmpty(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func uniq(s []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range s {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}
