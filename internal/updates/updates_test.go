package updates

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestParseAptList(t *testing.T) {
	out := `Listing...
openssl/stable-security 3.5.1-1+deb13u1 amd64 [upgradable from: 3.5.1-1]
tzdata/stable-updates,stable-updates 2025c-0+deb13u1 all [upgradable from: 2025b-4]
garbage line
`
	pk := parseAptList(out)
	if len(pk) != 2 {
		t.Fatalf("got %d packages: %+v", len(pk), pk)
	}
	if pk[0].Name != "openssl" || pk[0].To != "3.5.1-1+deb13u1" || pk[0].From != "3.5.1-1" || !pk[0].Security {
		t.Errorf("openssl: %+v", pk[0])
	}
	if pk[1].Name != "tzdata" || pk[1].Security {
		t.Errorf("tzdata: %+v", pk[1])
	}
}

func TestParseDnf(t *testing.T) {
	out := `
kernel-core.x86_64                 6.17.4-200.fc43            updates
openssl-libs.x86_64                1:3.5.1-2.fc43             updates
Obsoleting Packages
foo.x86_64  1-1  updates
__RC=100`
	pk := parseDnfCheck(out)
	if len(pk) != 2 || pk[0].Name != "kernel-core" || pk[1].To != "1:3.5.1-2.fc43" {
		t.Fatalf("got %+v", pk)
	}
	sec := parseDnfSecurity("FEDORA-2026-abc Important/Sec. openssl-libs-1:3.5.1-2.fc43.x86_64\n")
	if !sec["openssl-libs"] || sec["kernel-core"] {
		t.Errorf("security: %v", sec)
	}
}

type fakeExec struct{ out map[string]string }

func (f fakeExec) Exec(_ context.Context, _, cmd string, _ time.Duration) (string, error) {
	for k, v := range f.out {
		if strings.Contains(cmd, k) {
			return v, nil
		}
	}
	return "", nil
}

func TestCheckApt(t *testing.T) {
	x := fakeExec{out: map[string]string{
		"os-release": "os=Debian GNU/Linux 13 (trixie)\nkernel=6.12.38-amd64\npm=apt-get\nsudo=1\n",
		"apt list": "__LIST\nListing...\nopenssl/stable-security 3.5.1-1+deb13u1 amd64 [upgradable from: 3.5.1-1]\n" +
			"bash/stable 5.2.37-2+b1 amd64 [upgradable from: 5.2.37-2]\n__REBOOT\nyes\nlinux-image-6.12.41-amd64\n",
	}}
	st, err := Check(context.Background(), x, "n1")
	if err != nil {
		t.Fatal(err)
	}
	if st.Manager != "apt" || len(st.Packages) != 2 || st.Security != 1 || !st.RebootRequired || !st.CanApply || st.CanReboot {
		t.Fatalf("status %+v", st)
	}
	if st.Packages[0].Name != "openssl" {
		t.Errorf("security updates should sort first: %+v", st.Packages)
	}
	if st.Hint == "" {
		t.Error("expected a sudo hint when reboot isn't allowed")
	}
}

func TestSimulator(t *testing.T) {
	s := NewSimulator()
	st := s.Check("mock-1")
	if len(st.Packages) < 2 || st.Security == 0 {
		t.Fatalf("simulated status %+v", st)
	}
	s.applied["mock-1"] = time.Now()
	if st := s.Check("mock-1"); len(st.Packages) != 0 || !st.RebootRequired {
		t.Fatalf("after apply: %+v", st)
	}
	s.Reboot("mock-1")
	if st := s.Check("mock-1"); st.RebootRequired {
		t.Fatalf("after reboot: %+v", st)
	}
}
