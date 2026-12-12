package wrencomputer

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/canter0/canter/internal/provider/compute"
)

func TestBootstrapIPv4Recovery(t *testing.T) {
	for _, tc := range []struct {
		name        string
		wantError   bool
		wantNetwork bool
		wantCalls   string
		wantSleeps  int
	}{
		{name: "healthy"},
		{name: "ipv6-only", wantNetwork: true, wantCalls: "systemctl start systemd-networkd\nnetworkctl reload\nnetworkctl reconfigure enp1s0\n", wantSleeps: 1},
		{name: "no-route", wantNetwork: true, wantCalls: "systemctl start systemd-networkd\nnetworkctl reload\nnetworkctl reconfigure enp1s0\n", wantSleeps: 1},
		{name: "multiple", wantError: true},
		{name: "no-lease", wantError: true, wantNetwork: true, wantCalls: "systemctl start systemd-networkd\nnetworkctl reload\nnetworkctl reconfigure enp1s0\n", wantSleeps: 15},
		{name: "reload-error", wantError: true, wantNetwork: true, wantCalls: "systemctl start systemd-networkd\nnetworkctl reload\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			bin := filepath.Join(dir, "bin")
			if err := os.Mkdir(bin, 0o755); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"awk", "grep", "cat", "install"} {
				path, err := exec.LookPath(name)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(path, filepath.Join(bin, name)); err != nil {
					t.Fatal(err)
				}
			}
			stubs := map[string]string{
				"ip": `#!/bin/sh
case "$*" in
  '-o link show')
    printf '%s\n' '1: lo: <LOOPBACK,UP> mtu 65536 link/loopback 00:00:00:00:00:00 brd 00:00:00:00:00:00' '2: enp1s0: <BROADCAST,UP> mtu 1500 qdisc fq_codel state UP link/ether 02:00:00:00:00:ab brd ff:ff:ff:ff:ff:ff'
    if [ "$TEST_CASE" = multiple ]; then
      printf '%s\n' '3: enp2s0: <BROADCAST,UP> mtu 1500 qdisc fq_codel state UP link/ether 02:00:00:00:00:cd brd ff:ff:ff:ff:ff:ff'
    fi ;;
  '-o link show dev enp1s0')
    printf '%s\n' '2: enp1s0: <BROADCAST,UP> mtu 1500 qdisc fq_codel state UP link/ether 02:00:00:00:00:ab brd ff:ff:ff:ff:ff:ff' ;;
  '-4 -o addr show dev enp1s0 scope global')
    if [ "$TEST_CASE" = healthy ] || [ "$TEST_CASE" = no-route ] || [ -f "$TEST_DIR/lease" ]; then
      printf '%s\n' '2: enp1s0    inet 192.0.2.20/24 scope global dynamic enp1s0'
    fi ;;
  '-4 route show default dev enp1s0')
    if [ "$TEST_CASE" != no-route ] || [ -f "$TEST_DIR/lease" ]; then
      printf '%s\n' 'default via 192.0.2.1 dev enp1s0'
    fi ;;
  *) printf 'unexpected ip: %s\n' "$*" >&2; exit 2 ;;
esac
`,
				"timeout": `#!/bin/sh
[ "$1" = 5 ] || exit 2
shift
exec "$@"
`,
				"systemctl": `#!/bin/sh
printf 'systemctl %s\n' "$*" >> "$TEST_DIR/calls"
[ "$*" = 'start systemd-networkd' ]
`,
				"networkctl": `#!/bin/sh
printf 'networkctl %s\n' "$*" >> "$TEST_DIR/calls"
case "$*" in
  reload) [ "$TEST_CASE" != reload-error ] ;;
  'reconfigure enp1s0') : > "$TEST_DIR/reconfigured" ;;
  *) exit 2 ;;
esac
`,
				"sleep": `#!/bin/sh
[ "$1" = 1 ] && [ -f "$TEST_DIR/reconfigured" ] || exit 2
printf 'sleep\n' >> "$TEST_DIR/sleeps"
if [ "$TEST_CASE" != no-lease ]; then : > "$TEST_DIR/lease"; fi
`,
			}
			for name, content := range stubs {
				if err := os.WriteFile(filepath.Join(bin, name), []byte(content), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			script := strings.ReplaceAll(sandboxIPv4, "/etc/systemd/network", filepath.Join(dir, "network"))
			cmd := exec.Command("/bin/sh", "-eu", "-c", script)
			cmd.Env = []string{"PATH=" + bin, "TEST_DIR=" + dir, "TEST_CASE=" + tc.name}
			out, err := cmd.CombinedOutput()
			if (err != nil) != tc.wantError {
				t.Fatalf("error=%v output=%s", err, out)
			}
			if tc.name == "multiple" && !strings.Contains(string(out), "Expected one sandbox network interface") {
				t.Fatalf("ambiguous interfaces not rejected: %s", out)
			}
			if tc.name == "no-lease" && !strings.Contains(string(out), "Sandbox IPv4 route unavailable") {
				t.Fatalf("missing bounded failure: %s", out)
			}
			network, err := os.ReadFile(filepath.Join(dir, "network", "00-canter-sandbox.network"))
			if tc.wantNetwork {
				want := "[Match]\nMACAddress=02:00:00:00:00:ab\n\n[Network]\nDHCP=ipv4\nIPv6AcceptRA=yes\n\n[DHCPv4]\nClientIdentifier=mac\nUseRoutes=yes\n"
				if err != nil || string(network) != want {
					t.Fatalf("network file=%q err=%v", network, err)
				}
			} else if !os.IsNotExist(err) {
				t.Fatalf("unexpected network file: %q err=%v", network, err)
			}
			calls, err := os.ReadFile(filepath.Join(dir, "calls"))
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if string(calls) != tc.wantCalls {
				t.Fatalf("service calls=%q want=%q", calls, tc.wantCalls)
			}
			sleeps, err := os.ReadFile(filepath.Join(dir, "sleeps"))
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if got := strings.Count(string(sleeps), "sleep\n"); got != tc.wantSleeps {
				t.Fatalf("sleeps=%d want=%d", got, tc.wantSleeps)
			}
		})
	}
}

func TestBootstrapIPv4ScopeAndBudget(t *testing.T) {
	for _, desktop := range []bool{false, true} {
		t.Run(fmt.Sprintf("desktop=%t", desktop), func(t *testing.T) {
			config := BootstrapConfig{Sandbox: true, SSHPublicKey: bootstrapKey(t), SSHSourceCIDR: "203.0.113.5/32", Egress: "restricted", ImageVersion: "1", Desktop: desktop}
			script, err := Bootstrap(config)
			if err != nil {
				t.Fatal(err)
			}
			networkIndex := strings.Index(script, sandboxIPv4)
			aptIndex := strings.Index(script, "apt-get ")
			if networkIndex < 0 || aptIndex < 0 || networkIndex >= aptIndex {
				t.Fatal("network recovery must precede package installation")
			}
			for _, want := range []string{"ufw default deny incoming", "ufw default deny outgoing", "ufw deny out to 169.254.169.254", "ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub -E sha256"} {
				if !strings.Contains(script, want) {
					t.Errorf("bootstrap missing %q", want)
				}
			}
			cmd := exec.Command("/bin/sh", "-n")
			cmd.Stdin = strings.NewReader(script)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("shell syntax: %v: %s", err, out)
			}
			withHeadroom := script + strings.Repeat("x", 4096)
			if err := compute.ValidateUserData(withHeadroom); err != nil {
				t.Fatalf("user-data budget: bootstrap=%d raw-with-headroom=%d encoded=%d: %v", len(script), len(withHeadroom), base64.StdEncoding.EncodedLen(len(withHeadroom)), err)
			}
			for _, change := range []struct {
				name  string
				apply func(*BootstrapConfig)
			}{
				{"unpinned", func(c *BootstrapConfig) { c.ImageVersion = "" }},
				{"non-sandbox", func(c *BootstrapConfig) { c.Sandbox = false }},
			} {
				t.Run(change.name, func(t *testing.T) {
					other := config
					change.apply(&other)
					rendered, err := Bootstrap(other)
					if err != nil {
						t.Fatal(err)
					}
					if strings.Contains(rendered, sandboxIPv4) {
						t.Fatal("network recovery escaped pinned sandbox scope")
					}
				})
			}
		})
	}
}
