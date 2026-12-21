package wrencomputer

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/base64"
	"fmt"
	"net/netip"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
)

//go:embed guest.py
var guestHelper []byte

//go:embed guest_transfer.py
var guestTransfer []byte

//go:embed guest_initial_output.py
var guestInitialOutput []byte

func sandboxGuestHelper() []byte {
	entry := []byte("\nif __name__ == \"__main__\":")
	body, tail, ok := bytes.Cut(guestHelper, entry)
	if !ok {
		panic("guest helper entry point is missing")
	}
	return bytes.Join([][]byte{body, []byte("\n"), guestInitialOutput, []byte("\n"), guestTransfer, entry, tail}, nil)
}

//go:embed canter-apt
var canterApt []byte

// BootstrapConfig contains only one computer's public SSH key and the exact
// source network allowed to reach SSH. It never includes provider credentials.
type BootstrapConfig struct {
	SSHPublicKey  string
	SSHSourceCIDR string
	// Desktop selects the full graphical environment used by Wren computers.
	// Desktop=false installs a lean headless image for sandboxes.
	Desktop bool
	// Egress is "restricted" (free tier: only 80/443/53 out) or "standard"
	// (default allow minus private ranges and mail). Empty preserves the
	// existing Wren computer default-allow policy.
	Egress string
	// ImageVersion, when set for a sandbox, lets the bootstrap skip the
	// package install entirely on VMs booted from a prebuilt sandbox image
	// stamped with the same version. Missing/mismatched versions fall back
	// to the full install.
	ImageVersion string
	// Sandbox marks a Canter sandbox (not a Wren computer): with Desktop it
	// layers the sandbox package/tools install onto the desktop environment.
	Sandbox bool
}

const bootstrapDesktopPackages = `xvfb x11-utils x11-xserver-utils dmz-cursor-theme xdotool scrot xclip openbox dbus-x11 fonts-liberation libreoffice-writer libreoffice-calc`

const bootstrapSandboxPackages = `python3-venv python3-pip git curl jq zip unzip build-essential nodejs npm`

const bootstrapPreamble = `canter_computer_install_log=/var/log/canter-computer-install.log
trap 'canter_computer_rc=$?; if [ "$canter_computer_rc" -ne 0 ]; then tail -c 1800 "$canter_computer_install_log" >&2; fi' EXIT
(
set -eu
export DEBIAN_FRONTEND=noninteractive
`

// Cloned images need a stable DHCP identity and its accompanying routes.
const sandboxIPv4 = `canter_ipv4_ready() {
  ip -4 -o addr show dev "$canter_nic" scope global | grep -q ' inet ' &&
    ip -4 route show default dev "$canter_nic" | grep -q '^default '
}
canter_nic=$(ip -o link show | awk '/link\/ether/ {sub(/[:@].*/, "", $2); print $2}')
case "$canter_nic" in
  ''|*[!a-zA-Z0-9_.-]*) echo 'Expected one sandbox network interface' >&2; exit 1 ;;
esac
if ! canter_ipv4_ready; then
  canter_mac=$(ip -o link show dev "$canter_nic" | awk '{for (i=1;i<NF;i++) if ($i=="link/ether") print $(i+1)}')
  printf '%s\n' "$canter_mac" | grep -Eq '^([[:xdigit:]]{2}:){5}[[:xdigit:]]{2}$' || exit 1
  install -d -m 755 /etc/systemd/network
  cat > /etc/systemd/network/00-canter-sandbox.network <<CANTER_NETWORK
[Match]
MACAddress=$canter_mac

[Network]
DHCP=ipv4
IPv6AcceptRA=yes

[DHCPv4]
ClientIdentifier=mac
UseRoutes=yes
CANTER_NETWORK
  timeout 5 systemctl start systemd-networkd
  timeout 5 networkctl reload
  timeout 5 networkctl reconfigure "$canter_nic"
  canter_wait=0
  until canter_ipv4_ready; do
    if [ "$canter_wait" -ge 15 ]; then
      echo 'Sandbox IPv4 route unavailable' >&2
      exit 1
    fi
    sleep 1
    canter_wait=$((canter_wait+1))
  done
fi
`

const sandboxResolver = `[Resolve]\nDNS=1.1.1.1 9.9.9.9\nDomains=~.\n`
const installSandboxResolver = `mkdir -p /etc/systemd/resolved.conf.d
printf '` + sandboxResolver + `' > /etc/systemd/resolved.conf.d/canter.conf
`
const installGuestSSH = `printf 'PasswordAuthentication no\nKbdInteractiveAuthentication no\nPermitRootLogin no\nAllowUsers wren\nAllowTcpForwarding no\nX11Forwarding no\nPermitTunnel no\n' > /etc/ssh/sshd_config.d/00-canter-computer.conf
`

const headlessInstall = `apt-get install -y --no-install-recommends python3 python-is-python3 ` + bootstrapSandboxPackages + ` openssh-server ufw ca-certificates
`

const createWrenAccount = `id wren >/dev/null 2>&1 || useradd -m -s /bin/bash wren
passwd -l wren >/dev/null
install -d -m 700 -o wren -g wren /home/wren/.ssh /home/wren/.canter
install -d -m 700 -o wren -g wren /workspace
`

var installCanterApt = `printf '%s' '` + base64.StdEncoding.EncodeToString(canterApt) + `' | base64 -d > /usr/local/sbin/canter-apt
chown root:root /usr/local/sbin/canter-apt
chmod 755 /usr/local/sbin/canter-apt
printf 'wren ALL=(root) NOPASSWD: /usr/local/sbin/canter-apt\n' > /etc/sudoers.d/canter-apt
chmod 440 /etc/sudoers.d/canter-apt
visudo -cf /etc/sudoers.d/canter-apt
`

func compressedBase64(raw []byte) string {
	var buf bytes.Buffer
	writer := gzip.NewWriter(&buf)
	writer.Write(raw)
	writer.Close()
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

var (
	encodedComputerGuest = sync.OnceValue(func() string { return compressedBase64(guestHelper) })
	encodedSandboxGuest  = sync.OnceValue(func() string { return compressedBase64(sandboxGuestHelper()) })
	encodedSnapshot      = sync.OnceValue(func() string { return compressedBase64(sandboxSnapshotHelper) })
)

// Bootstrap returns a fixed guest setup script for the existing SDK boot-proof
// wrapper. The final stdout line is the guest host-key SHA256 fingerprint.
// The caller must obtain that proof through its trusted M1 boot receipt, not
// accept an unverified host key discovered on the network.
func Bootstrap(config BootstrapConfig) (string, error) {
	key, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(config.SSHPublicKey))
	if err != nil || len(rest) != 0 || len(options) != 0 {
		return "", fmt.Errorf("one SSH public key without options is required")
	}
	source, err := netip.ParsePrefix(config.SSHSourceCIDR)
	if err != nil || !source.Addr().Is4() || source.Bits() < 24 {
		return "", fmt.Errorf("computer SSH requires an explicit IPv4 source range of /24 or smaller")
	}
	publicKey := base64.StdEncoding.EncodeToString(ssh.MarshalAuthorizedKey(key))
	// guest.py exceeds the safe user-data budget uncompressed; the helper is
	// gzip'd before base64 so the bootstrap stays under the cap. The file
	// lands byte-identical after base64|gzip -d.
	guest := encodedComputerGuest
	if config.Sandbox || config.Egress != "" {
		guest = encodedSandboxGuest
	}
	helper, snapshot := guest(), encodedSnapshot()
	var script strings.Builder
	script.Grow(len(helper) + len(snapshot) + len(installCanterApt) + 4096)
	write := script.WriteString
	write(bootstrapPreamble)
	if config.Sandbox && config.ImageVersion != "" {
		write(sandboxIPv4)
	}
	if config.Desktop || config.ImageVersion == "" {
		write("apt-get update -qq\n")
	}
	if config.Desktop {
		desktopPackages := bootstrapDesktopPackages
		if config.Sandbox {
			desktopPackages += " " + bootstrapSandboxPackages
		}
		write(`apt-get install -y --no-install-recommends python3 python-is-python3 python3-venv python3-pip python3-openpyxl python3-docx python3-pil python3-requests python3-pypdf python3-reportlab poppler-utils git zip unzip jq openssh-server ufw ca-certificates curl ` + desktopPackages + `
if ! command -v google-chrome >/dev/null; then
  curl --fail --silent --show-error --location --proto '=https' --tlsv1.2 https://dl.google.com/linux/direct/google-chrome-stable_current_amd64.deb -o /tmp/canter-chrome.deb
  apt-get install -y /tmp/canter-chrome.deb
  rm -f /tmp/canter-chrome.deb
fi
`)
	} else if config.ImageVersion != "" {
		write(`if [ "$(cat /opt/canter/sandbox-image-version 2>/dev/null)" != "` + config.ImageVersion + `" ]; then
apt-get update -qq
`)
		write(headlessInstall)
		write(installCanterApt)
		write(`install -d -m 755 -o root -g root /opt/canter
touch /opt/canter/sandbox
printf '%s\n' '` + config.ImageVersion + `' > /opt/canter/sandbox-image-version
fi
`)
	} else {
		write(headlessInstall)
	}
	write(createWrenAccount)
	write(`printf '%s' 'restrict,command="python3 /opt/canter/computer-agent.py" ' > /home/wren/.ssh/authorized_keys
printf '%s' '`)
	write(publicKey)
	write(`' | base64 -d >> /home/wren/.ssh/authorized_keys
chown wren:wren /home/wren/.ssh/authorized_keys
chmod 600 /home/wren/.ssh/authorized_keys
install -d -m 755 -o root -g root /opt/canter
printf '%s' '`)
	write(helper)
	write(`' | base64 -d | gzip -d > /opt/canter/computer-agent.py
chown root:root /opt/canter/computer-agent.py
chmod 755 /opt/canter/computer-agent.py
printf '%s' '`)
	write(snapshot)
	write(`' | base64 -d | gzip -d > /opt/canter/sandbox-snapshot.py
chown root:root /opt/canter/sandbox-snapshot.py
chmod 644 /opt/canter/sandbox-snapshot.py
`)
	if (!config.Desktop && config.ImageVersion == "") || (config.Desktop && config.Sandbox) {
		write(installCanterApt)
		write(`touch /opt/canter/sandbox
`)
	}
	if config.Desktop {
		write(`cat > /opt/canter/desktop.sh <<'CANTER_DESKTOP'
#!/bin/bash
set -euo pipefail
export DISPLAY=:99
Xvfb :99 -screen 0 1280x800x24 -nolisten tcp &
for attempt in $(seq 1 30); do xdpyinfo -display :99 >/dev/null 2>&1 && break; sleep 1; done
export XCURSOR_THEME=DMZ-White
export XCURSOR_SIZE=24
printf 'Xcursor.theme: DMZ-White\nXcursor.size: 24\n' | xrdb -merge
xsetroot -solid '#24272b' -cursor_name left_ptr
openbox >/dev/null 2>&1 &
canter_wm_pid=$!
for attempt in $(seq 1 30); do xprop -root _NET_SUPPORTING_WM_CHECK 2>/dev/null | grep -q 'window id' && break; sleep 0.1; done
google-chrome --user-data-dir=/workspace/.browser --no-first-run --no-default-browser-check --disable-dev-shm-usage --password-store=basic --start-maximized --window-size=1280,800 about:blank >/dev/null 2>&1 &
# Keep the desktop service alive when Chrome is deliberately quiesced for a
# profile checkpoint. Browser exit must not restart the X server underneath it.
wait "$canter_wm_pid"
CANTER_DESKTOP
chmod 755 /opt/canter/desktop.sh
cat > /etc/systemd/system/canter-desktop.service <<'CANTER_UNIT'
[Unit]
Description=Private Wren desktop
After=network-online.target
Wants=network-online.target
[Service]
Type=simple
User=wren
Group=wren
Environment=HOME=/home/wren
Environment=DISPLAY=:99
WorkingDirectory=/workspace
ExecStart=/opt/canter/desktop.sh
Restart=always
RestartSec=3
KillMode=control-group
[Install]
WantedBy=multi-user.target
CANTER_UNIT
`)
	}
	if !config.Desktop || config.Sandbox {
		// Fresh images already loaded this drop-in at boot. Older images
		// still get the same configuration before we restrict egress.
		write(`if ! printf '` + sandboxResolver + `' | cmp -s - /etc/systemd/resolved.conf.d/canter.conf || ! systemctl is-active --quiet systemd-resolved; then
` + installSandboxResolver + `systemctl restart systemd-resolved
fi
systemctl is-active --quiet systemd-resolved
`)
	}
	write(installGuestSSH)
	write("ufw default deny incoming\n")
	if config.Egress == "" || config.Egress == "standard" {
		write("ufw default allow outgoing\n")
	}
	write(`ufw allow from ` + source.Masked().String() + ` to any port 22 proto tcp
# A guest must never use its metadata endpoint to retrieve bootstrap material.
ufw deny out to 169.254.169.254
`)
	if config.Egress == "restricted" || config.Egress == "standard" {
		write(`ufw deny out to 10.0.0.0/8
ufw deny out to 172.16.0.0/12
ufw deny out to 192.168.0.0/16
ufw deny out to 100.64.0.0/10
ufw deny out to any port 25 proto tcp
`)
	}
	if config.Egress == "restricted" {
		write(`ufw default deny outgoing
ufw allow out to any port 80 proto tcp
ufw allow out to any port 443 proto tcp
ufw allow out to any port 53
ufw allow out to any port 123 proto udp
`)
	}
	write(`ufw --force enable
install -d -m 755 -o root -g root /run/sshd
sshd -t
`)
	if config.Desktop {
		write("systemctl daemon-reload\nsystemctl enable --now canter-desktop.service\n")
	}
	write(`systemctl restart ssh
systemctl is-active --quiet ssh
`)
	if config.Desktop {
		write("systemctl is-active --quiet canter-desktop.service\n")
	}
	write(`python3 -m py_compile /opt/canter/computer-agent.py
python3 -m py_compile /opt/canter/sandbox-snapshot.py
) > "$canter_computer_install_log" 2>&1
ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub -E sha256 | awk '{print $2}'
`)
	if script.Len() > 60000 {
		return "", fmt.Errorf("computer bootstrap exceeds safe user-data size")
	}
	return strings.TrimSpace(script.String()), nil
}

// ImageBuildBootstrap is the user-data script for building a prebuilt
// sandbox image: the full headless package set, the wren account layout, and
// canter-apt, but no per-sandbox material (no keys, helper, CIDR or egress
// rules). It ends by cleaning the machine for imaging and powering off.
func ImageBuildBootstrap(version string) string {
	return `#!/bin/bash
set -e
` + bootstrapPreamble + `apt-get update -qq
` + headlessInstall + createWrenAccount + `install -d -m 755 -o root -g root /opt/canter
` + installCanterApt + installSandboxResolver + installGuestSSH + `touch /opt/canter/sandbox
printf '%s\n' '` + version + `' > /opt/canter/sandbox-image-version
apt-get clean
# Keep package indexes for canter-apt install on the first boot.
rm -f /var/cache/apt/*.bin
cloud-init clean --logs --machine-id --seed
rm -f /etc/ssh/ssh_host_*
truncate -s 0 /var/log/wtmp /var/log/btmp /var/log/lastlog /var/log/faillog 2>/dev/null || true
sync
fstrim / || true
) > "$canter_computer_install_log" 2>&1
poweroff
`
}
