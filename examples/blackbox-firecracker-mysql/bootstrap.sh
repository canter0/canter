set -eu

umask 027
PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
export PATH

HOST_MEMORY_MIB=@@HOST_MEMORY_MIB@@
HOST_RESERVE_MIB=@@HOST_RESERVE_MIB@@
GUEST_COUNT=@@GUEST_COUNT@@
GUEST_MEMORY_MIB=@@GUEST_MEMORY_MIB@@
GUEST_VCPU=@@GUEST_VCPU@@
FIRECRACKER_VERSION=@@FIRECRACKER_VERSION@@
FIRECRACKER_URL='@@FIRECRACKER_URL@@'
FIRECRACKER_SHA256=@@FIRECRACKER_SHA256@@
UBUNTU_SNAPSHOT=@@UBUNTU_SNAPSHOT@@
MYSQL_SERVER_VERSION='@@MYSQL_SERVER_VERSION@@'
LINUX_IMAGE_VIRTUAL_VERSION='@@LINUX_IMAGE_VIRTUAL_VERSION@@'
ROOTFS_URL='@@ROOTFS_URL@@'
ROOTFS_SHA256=@@ROOTFS_SHA256@@
MYSQL_READINESS_PASSWORD=$(tr -d '-' </proc/sys/kernel/random/uuid)
[ -n "$MYSQL_READINESS_PASSWORD" ] || { printf 'FATAL: could not generate readiness credential\n' >&2; exit 1; }

STATE_DIR=/var/lib/canter-firecracker-mysql
BUILD_DIR=$STATE_DIR/build
GUEST_DIR=$STATE_DIR/guests
JAILER_BASE=/srv/jailer
STARTER_DIR=/usr/local/lib/canter-firecracker-mysql
LOG_FILE=$STATE_DIR/bootstrap.log

fail() {
  printf 'FATAL: %s\n' "$*" >&2
  exit 1
}

log() {
  printf '%s\n' "$*" | tee -a "$LOG_FILE" >&2
}

verify_sha256() {
  expected=$1
  path=$2
  printf '%s  %s\n' "$expected" "$path" | sha256sum --check --status || fail "SHA-256 mismatch for $path"
}

install -d -m 0750 "$STATE_DIR" "$BUILD_DIR" "$GUEST_DIR"
: >"$LOG_FILE"

[ "$(uname -m)" = x86_64 ] || fail "this pinned guest build requires an x86_64 host"
. /etc/os-release
[ "$ID" = ubuntu ] && [ "$VERSION_ID" = 24.04 ] || fail "host must be Ubuntu 24.04"

# Firecracker's documented host requirement is real read/write access to KVM.
# This gate intentionally runs before downloading or constructing anything.
if [ ! -r /dev/kvm ] || [ ! -w /dev/kvm ]; then
  fail "nested KVM unavailable: Firecracker requires read/write /dev/kvm"
fi

# Readable /dev/kvm is not proof the host can actually create a VM. Exercise the
# real ioctl contract (API version, then VM creation) before apt or downloads.
if ! python3 - <<'PY_KVM' >>"$LOG_FILE" 2>&1
import fcntl
import os
with open('/dev/kvm', 'r+b', buffering=0) as kvm:
    if fcntl.ioctl(kvm, 0xae00, 0) != 12:  # KVM_GET_API_VERSION
        raise RuntimeError('unsupported KVM API version')
    os.close(fcntl.ioctl(kvm, 0xae01, 0))  # KVM_CREATE_VM
PY_KVM
then
  fail "nested KVM unavailable: cannot create a KVM VM on this host"
fi

memtotal_kib=$(awk '/^MemTotal:/ {print $2}' /proc/meminfo)
# A nominal 1024 MiB flavor reports slightly less to Linux after firmware/kernel reservations.
[ "$memtotal_kib" -ge 900000 ] && [ "$memtotal_kib" -le 1100000 ] || fail "c1 host is not in the required 1024 MiB memory envelope"
[ $((HOST_MEMORY_MIB - HOST_RESERVE_MIB - GUEST_COUNT * GUEST_MEMORY_MIB)) -eq 140 ] || fail "invalid 384 MiB host reserve or guest memory budget"

export DEBIAN_FRONTEND=noninteractive
apt-get update
apt-get install -y --no-install-recommends ca-certificates coreutils cpu-checker curl e2fsprogs findutils iproute2 mysql-client-core-8.0 passwd procps tar xz-utils

# /dev/kvm can exist but still be unusable when the provider has not enabled nested KVM.
# kvm-ok performs a host capability check; Firecracker startup below is the final ioctl test.
if ! kvm-ok >>"$LOG_FILE" 2>&1; then
  fail "nested KVM unavailable: kvm-ok rejected this host"
fi

log "downloading and verifying Firecracker $FIRECRACKER_VERSION"
curl --fail --location --proto '=https' --tlsv1.2 --output "$BUILD_DIR/firecracker.tgz" "$FIRECRACKER_URL"
verify_sha256 "$FIRECRACKER_SHA256" "$BUILD_DIR/firecracker.tgz"
tar -xzf "$BUILD_DIR/firecracker.tgz" -C "$BUILD_DIR"
install -m 0555 "$BUILD_DIR/release-v${FIRECRACKER_VERSION}-x86_64/firecracker-v${FIRECRACKER_VERSION}-x86_64" /usr/local/bin/firecracker
install -m 0555 "$BUILD_DIR/release-v${FIRECRACKER_VERSION}-x86_64/jailer-v${FIRECRACKER_VERSION}-x86_64" /usr/local/bin/jailer

firecracker_version=$(/usr/local/bin/firecracker --version 2>/dev/null | sed -n '1p')
jailer_version=$(/usr/local/bin/jailer --version 2>/dev/null | sed -n '1p')
[ "$firecracker_version" = "Firecracker v${FIRECRACKER_VERSION}" ] || fail "installed Firecracker version mismatch: $firecracker_version"
[ "$jailer_version" = "Jailer v${FIRECRACKER_VERSION}" ] || fail "installed jailer version mismatch: $jailer_version"
[ "$(stat -c '%u:%g:%a' /usr/local/bin/firecracker)" = '0:0:555' ] || fail "host Firecracker binary is not root-owned read/execute-only"
[ "$(stat -c '%u:%g:%a' /usr/local/bin/jailer)" = '0:0:555' ] || fail "host jailer binary is not root-owned read/execute-only"

log "downloading and verifying the fixed Ubuntu Noble guest root tree"
curl --fail --location --proto '=https' --tlsv1.2 --output "$BUILD_DIR/ubuntu-root.tar.xz" "$ROOTFS_URL"
verify_sha256 "$ROOTFS_SHA256" "$BUILD_DIR/ubuntu-root.tar.xz"

ROOT_TREE=$BUILD_DIR/root-tree
install -d -m 0755 "$ROOT_TREE"
tar -xJpf "$BUILD_DIR/ubuntu-root.tar.xz" -C "$ROOT_TREE"

# All guest packages are resolved from an immutable Ubuntu archive timestamp.
# apt validates signed Release metadata and each package hash from that snapshot.
# The base image also carries the floating ubuntu.sources entry; remove every
# stock .list/.sources input so the snapshot is the only binary archive source.
install -d -m 0755 "$ROOT_TREE/etc/apt/sources.list.d"
find "$ROOT_TREE/etc/apt/sources.list.d" -mindepth 1 -maxdepth 1 \( -type f -o -type l \) \( -name '*.list' -o -name '*.sources' \) -delete
cat >"$ROOT_TREE/etc/apt/sources.list.d/canter-snapshot.sources" <<EOF_SOURCES
Types: deb
URIs: https://snapshot.ubuntu.com/ubuntu/${UBUNTU_SNAPSHOT}/
Suites: noble noble-updates noble-security
Components: main restricted universe
Signed-By: /usr/share/keyrings/ubuntu-archive-keyring.gpg
Check-Valid-Until: no
EOF_SOURCES
: >"$ROOT_TREE/etc/apt/sources.list"
printf '#!/bin/sh\nexit 101\n' >"$ROOT_TREE/usr/sbin/policy-rc.d"
chmod 0755 "$ROOT_TREE/usr/sbin/policy-rc.d"
cp --remove-destination /etc/resolv.conf "$ROOT_TREE/etc/resolv.conf"

cleanup_mounts() {
  umount "$ROOT_TREE/dev/pts" 2>/dev/null || true
  umount "$ROOT_TREE/dev" 2>/dev/null || true
  umount "$ROOT_TREE/proc" 2>/dev/null || true
  umount "$ROOT_TREE/sys" 2>/dev/null || true
}
trap cleanup_mounts EXIT INT TERM
mount -t proc proc "$ROOT_TREE/proc"
mount -t sysfs sys "$ROOT_TREE/sys"
mount --bind /dev "$ROOT_TREE/dev"
mount --bind /dev/pts "$ROOT_TREE/dev/pts"

log "upgrading the guest root tree to the pinned security snapshot"
chroot "$ROOT_TREE" /usr/bin/env DEBIAN_FRONTEND=noninteractive apt-get update
chroot "$ROOT_TREE" /usr/bin/env DEBIAN_FRONTEND=noninteractive apt-get dist-upgrade -y --no-install-recommends
log "installing signed snapshot packages into the guest root tree"
chroot "$ROOT_TREE" /usr/bin/env DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends iproute2 linux-image-virtual mysql-server
chroot "$ROOT_TREE" apt-get clean
cleanup_mounts
trap - EXIT INT TERM

mysql_server_version=$(chroot "$ROOT_TREE" dpkg-query -W -f='${Version}' mysql-server-8.0)
linux_image_virtual_version=$(chroot "$ROOT_TREE" dpkg-query -W -f='${Version}' linux-image-virtual)
[ "$mysql_server_version" = "$MYSQL_SERVER_VERSION" ] || fail "mysql-server-8.0 is $mysql_server_version, expected pinned snapshot version $MYSQL_SERVER_VERSION"
[ "$linux_image_virtual_version" = "$LINUX_IMAGE_VIRTUAL_VERSION" ] || fail "linux-image-virtual is $linux_image_virtual_version, expected pinned snapshot version $LINUX_IMAGE_VIRTUAL_VERSION"

kernel_path=$(readlink -f "$ROOT_TREE/boot/vmlinuz")
initrd_path=$(readlink -f "$ROOT_TREE/boot/initrd.img")
[ -f "$kernel_path" ] && [ -f "$initrd_path" ] || fail "snapshot kernel or initramfs was not installed"
install -m 0444 "$kernel_path" "$GUEST_DIR/vmlinux"
install -m 0444 "$initrd_path" "$GUEST_DIR/initrd.img"

cat >"$ROOT_TREE/etc/mysql/mysql.conf.d/90-canter-low-memory.cnf" <<'EOF_MYSQL'
[mysqld]
bind-address=0.0.0.0
mysqlx=OFF
skip-name-resolve
performance-schema=OFF
disable-log-bin
max-connections=10
table-open-cache=128
table-definition-cache=128
thread-cache-size=0
innodb-buffer-pool-size=32M
innodb-log-buffer-size=4M
key-buffer-size=8M
tmp-table-size=8M
max-heap-table-size=8M
sort-buffer-size=256K
read-buffer-size=256K
read-rnd-buffer-size=256K
innodb-flush-method=O_DIRECT
EOF_MYSQL
chroot "$ROOT_TREE" /usr/sbin/mysqld --validate-config
if chroot "$ROOT_TREE" dpkg-query --show mariadb-server >/dev/null 2>&1; then
  fail "MariaDB was installed; this contract requires Oracle MySQL"
fi

cat >"$ROOT_TREE/usr/local/sbin/canter-network" <<'EOF_NETWORK_SCRIPT'
#!/bin/sh
set -eu
guest_ip=
for argument in $(cat /proc/cmdline); do
  case "$argument" in
    canter_ip=*) guest_ip=${argument#canter_ip=} ;;
  esac
done
[ -n "$guest_ip" ] || { echo 'missing canter_ip kernel argument' >&2; exit 1; }
ip link set eth0 up
ip address add "$guest_ip" dev eth0
EOF_NETWORK_SCRIPT
chmod 0755 "$ROOT_TREE/usr/local/sbin/canter-network"

cat >"$ROOT_TREE/etc/systemd/system/canter-network.service" <<'EOF_NETWORK_UNIT'
[Unit]
Description=Configure the isolated Canter TAP endpoint
Before=network.target mysql.service

[Service]
Type=oneshot
ExecStart=/usr/local/sbin/canter-network
RemainAfterExit=yes

[Install]
WantedBy=multi-user.target
EOF_NETWORK_UNIT

cat >"$ROOT_TREE/usr/local/sbin/canter-mysql-user" <<EOF_MYSQL_USER
#!/bin/sh
set -eu
i=0
until mysqladmin --protocol=socket -uroot ping >/dev/null 2>&1; do
  i=\$((i + 1))
  [ "\$i" -lt 60 ] || { echo 'local MySQL startup timed out' >&2; exit 1; }
  sleep 1
done
mysql --protocol=socket -uroot <<'EOF_SQL'
CREATE USER IF NOT EXISTS 'canter'@'10.200.%' IDENTIFIED WITH caching_sha2_password BY '${MYSQL_READINESS_PASSWORD}';
GRANT USAGE ON *.* TO 'canter'@'10.200.%';
FLUSH PRIVILEGES;
EOF_SQL
EOF_MYSQL_USER
chmod 0700 "$ROOT_TREE/usr/local/sbin/canter-mysql-user"

cat >"$ROOT_TREE/etc/systemd/system/canter-mysql-user.service" <<'EOF_MYSQL_USER_UNIT'
[Unit]
Description=Create the host-side SQL readiness principal
Requires=mysql.service canter-network.service
After=mysql.service canter-network.service

[Service]
Type=oneshot
ExecStart=/usr/local/sbin/canter-mysql-user
RemainAfterExit=yes

[Install]
WantedBy=multi-user.target
EOF_MYSQL_USER_UNIT

install -d -m 0755 "$ROOT_TREE/etc/systemd/system/mysql.service.d" "$ROOT_TREE/etc/systemd/system/multi-user.target.wants"
cat >"$ROOT_TREE/etc/systemd/system/mysql.service.d/canter-network.conf" <<'EOF_MYSQL_ORDER'
[Unit]
Requires=canter-network.service
After=canter-network.service
EOF_MYSQL_ORDER
ln -sfn ../canter-network.service "$ROOT_TREE/etc/systemd/system/multi-user.target.wants/canter-network.service"
ln -sfn ../canter-mysql-user.service "$ROOT_TREE/etc/systemd/system/multi-user.target.wants/canter-mysql-user.service"
rm -f "$ROOT_TREE/var/lib/mysql/auto.cnf"

log "constructing the independent ext4 guest disk template"
truncate -s 2048M "$BUILD_DIR/rootfs-base.ext4"
mkfs.ext4 -F -q -L canter-mysql -d "$ROOT_TREE" "$BUILD_DIR/rootfs-base.ext4"

[ "$(stat -fc %T /sys/fs/cgroup)" = cgroup2fs ] || fail "systemd cgroup v2 is required for Firecracker resource confinement"

create_jailer_user() {
  guest=$1
  user=fc-mysql-$guest
  if getent passwd "$user" >/dev/null; then
    fail "refusing to reuse existing jailer account $user"
  fi
  useradd --system --user-group --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin "$user"
}

create_jailer_user 1
create_jailer_user 2
MYSQL_1_UID=$(id -u fc-mysql-1)
MYSQL_1_GID=$(id -g fc-mysql-1)
MYSQL_2_UID=$(id -u fc-mysql-2)
MYSQL_2_GID=$(id -g fc-mysql-2)
for numeric_id in "$MYSQL_1_UID" "$MYSQL_1_GID" "$MYSQL_2_UID" "$MYSQL_2_GID"; do
  case "$numeric_id" in
    ''|*[!0-9]*) fail "jailer account did not resolve to numeric uid/gid" ;;
  esac
done
[ "$MYSQL_1_UID" != 0 ] && [ "$MYSQL_1_GID" != 0 ] && [ "$MYSQL_2_UID" != 0 ] && [ "$MYSQL_2_GID" != 0 ] || fail "jailer accounts must not use uid/gid zero"
[ "$MYSQL_1_UID" != "$MYSQL_2_UID" ] || fail "mysql-1 and mysql-2 must not share a jailer uid"
[ "$MYSQL_1_GID" != "$MYSQL_2_GID" ] || fail "mysql-1 and mysql-2 must not share a jailer gid"

prepare_jail() {
  guest=$1
  uid=$2
  gid=$3
  jail_instance=$JAILER_BASE/firecracker/mysql-${guest}
  jail_root=$jail_instance/root
  if [ -e "$jail_instance" ] || [ -L "$jail_instance" ]; then
    fail "refusing pre-existing jail instance $jail_instance"
  fi
  install -d -m 0755 "$JAILER_BASE" "$JAILER_BASE/firecracker" "$jail_instance"
  install -d -m 0755 "$jail_root"
  for jail_path in "$JAILER_BASE" "$JAILER_BASE/firecracker" "$jail_instance" "$jail_root"; do
    [ "$(stat -c '%u:%g:%a' "$jail_path")" = '0:0:755' ] || fail "jailer input path $jail_path is not root-owned and unwritable"
  done
  install -m 0444 "$GUEST_DIR/vmlinux" "$jail_root/vmlinux"
  install -m 0444 "$GUEST_DIR/initrd.img" "$jail_root/initrd.img"
  cp --reflink=auto --sparse=always "$BUILD_DIR/rootfs-base.ext4" "$jail_root/rootfs.ext4"
  chown "$uid:$gid" "$jail_root/rootfs.ext4"
  chmod 0600 "$jail_root/rootfs.ext4"
  [ "$(stat -c '%u:%g:%a' "$jail_root/rootfs.ext4")" = "$uid:$gid:600" ] || fail "mysql-$guest root disk ownership or mode is incorrect"
  [ "$(stat -c '%u:%g:%a' "$jail_root/vmlinux")" = '0:0:444' ] || fail "mysql-$guest kernel is not root-owned read-only"
  [ "$(stat -c '%u:%g:%a' "$jail_root/initrd.img")" = '0:0:444' ] || fail "mysql-$guest initramfs is not root-owned read-only"
}

prepare_jail 1 "$MYSQL_1_UID" "$MYSQL_1_GID"
prepare_jail 2 "$MYSQL_2_UID" "$MYSQL_2_GID"

write_config() {
  guest=$1
  tap=$2
  guest_ip=$3
  mac=$4
  jail_root=$JAILER_BASE/firecracker/mysql-${guest}/root
  cat >"$jail_root/firecracker.json" <<EOF_CONFIG
{
  "boot-source": {
    "kernel_image_path": "/vmlinux",
    "initrd_path": "/initrd.img",
    "boot_args": "reboot=k panic=1 pci=off root=/dev/vda rw 8250.nr_uarts=0 loglevel=1 canter_ip=${guest_ip}/30"
  },
  "drives": [
    {
      "drive_id": "rootfs",
      "path_on_host": "/rootfs.ext4",
      "is_root_device": true,
      "is_read_only": false
    }
  ],
  "machine-config": {
    "vcpu_count": ${GUEST_VCPU},
    "mem_size_mib": ${GUEST_MEMORY_MIB},
    "smt": false,
    "track_dirty_pages": false
  },
  "network-interfaces": [
    {
      "iface_id": "eth0",
      "guest_mac": "$mac",
      "host_dev_name": "$tap"
    }
  ]
}
EOF_CONFIG
  chmod 0444 "$jail_root/firecracker.json"
}

write_config 1 tap-mysql-1 10.200.1.2 06:00:ac:10:00:01
write_config 2 tap-mysql-2 10.200.2.2 06:00:ac:10:00:02

create_netns_tap() {
  guest=$1
  tap=$2
  host_cidr=$3
  owner_user=$4
  owner_group=$5
  netns=fc-mysql-$guest
  install -d -m 0755 /run/netns
  [ "$(stat -c '%u:%g:%a' /run/netns)" = '0:0:755' ] || fail "network namespace directory is not root-owned and unwritable"
  if [ -e "/run/netns/$netns" ] || [ -L "/run/netns/$netns" ]; then
    fail "refusing pre-existing network namespace $netns"
  fi
  if ip link show "$tap" >/dev/null 2>&1; then
    fail "refusing pre-existing TAP device $tap"
  fi
  ip netns add "$netns" || fail "could not create network namespace $netns"
  ip tuntap add dev "$tap" mode tap user "$owner_user" group "$owner_group"
  ip link set dev "$tap" netns "$netns"
  ip netns exec "$netns" ip link set lo up
  ip netns exec "$netns" ip address add "$host_cidr" dev "$tap"
  ip netns exec "$netns" ip link set "$tap" up
}

# Each guest gets a separate network namespace plus an unbridged /30 TAP network.
# The TAP is created in the host namespace only long enough to move it into the
# guest namespace; it is never addressed or brought up in the host namespace.
create_netns_tap 1 tap-mysql-1 10.200.1.1/30 fc-mysql-1 fc-mysql-1
create_netns_tap 2 tap-mysql-2 10.200.2.1/30 fc-mysql-2 fc-mysql-2

install -d -m 0755 "$STARTER_DIR"
cat >"$STARTER_DIR/start-jailed" <<'EOF_START_JAILED'
#!/bin/sh
set -eu

guest=${1:-}
case "$guest" in
  1|2) ;;
  *) echo 'usage: start-jailed 1|2' >&2; exit 64 ;;
esac

user=fc-mysql-$guest
uid=$(id -u "$user")
gid=$(id -g "$user")
case "$uid:$gid" in
  *[!0-9:]*) echo "non-numeric jailer identity for $user" >&2; exit 65 ;;
esac

exec /usr/local/bin/jailer \
  --id "mysql-$guest" \
  --exec-file /usr/local/bin/firecracker \
  --uid "$uid" \
  --gid "$gid" \
  --cgroup-version 2 \
  --parent-cgroup "system.slice/canter-mysql-firecracker@$guest.service" \
  --chroot-base-dir /srv/jailer \
  --netns "/run/netns/fc-mysql-$guest" \
  --resource-limit no-file=128 \
  -- \
  --api-sock /run/firecracker.sock \
  --config-file /firecracker.json
EOF_START_JAILED
chmod 0755 "$STARTER_DIR/start-jailed"
[ "$(stat -c '%u:%g:%a' "$STARTER_DIR/start-jailed")" = '0:0:755' ] || fail "jailer starter is not root-owned and unwritable"

# Each cap is the contracted guest memory plus a 70 MiB Firecracker/VMM overhead
# allowance. Two 320 MiB service caps plus the 384 MiB host reserve exactly fit
# the 1024 MiB host contract, so the caps cannot erode the required reserve.
FIRECRACKER_HOST_OVERHEAD_MIB=70
SERVICE_MEMORY_MAX_MIB=$((GUEST_MEMORY_MIB + FIRECRACKER_HOST_OVERHEAD_MIB))
SERVICE_CPU_QUOTA_PERCENT=$((GUEST_VCPU * 100))
[ $((SERVICE_MEMORY_MAX_MIB * GUEST_COUNT + HOST_RESERVE_MIB)) -le "$HOST_MEMORY_MIB" ] || fail "Firecracker cgroup memory caps exceed the contracted host reserve"

cat >/etc/systemd/system/canter-mysql-firecracker@.service <<EOF_FIRECRACKER_UNIT
[Unit]
Description=Canter Oracle MySQL Firecracker guest %i
After=network.target

[Service]
Type=simple
Slice=system.slice
ExecStart=$STARTER_DIR/start-jailed %i
Restart=no
UMask=0077
CPUQuota=${SERVICE_CPU_QUOTA_PERCENT}%
MemoryMax=${SERVICE_MEMORY_MAX_MIB}M
TasksMax=32
LimitNOFILE=128
StandardInput=null
StandardOutput=null
StandardError=journal
KillMode=control-group
TimeoutStopSec=15s

[Install]
WantedBy=multi-user.target
EOF_FIRECRACKER_UNIT

systemctl daemon-reload
systemctl enable canter-mysql-firecracker@1.service canter-mysql-firecracker@2.service

sql_ready() {
  guest_name=$1
  guest_ip=$2
  netns=fc-mysql-${guest_name#mysql-}
  attempt=0
  while [ "$attempt" -lt 180 ]; do
    result=$(MYSQL_PWD="$MYSQL_READINESS_PASSWORD" ip netns exec "$netns" mysql --protocol=TCP --ssl-mode=DISABLED --get-server-public-key --connect-timeout=2 --host="$guest_ip" --user=canter --batch --skip-column-names --execute='SELECT 1' 2>/dev/null || true)
    if [ "$result" = 1 ]; then
      printf '%s\n' "$result"
      return 0
    fi
    if ! systemctl is-active --quiet "canter-mysql-firecracker@${guest_name#mysql-}.service"; then
      journalctl --no-pager -u "canter-mysql-firecracker@${guest_name#mysql-}.service" >&2 || true
      fail "$guest_name stopped before SQL readiness"
    fi
    attempt=$((attempt + 1))
    sleep 2
  done
  fail "$guest_name did not return 1 for SELECT 1"
}

check_boot_memory() {
  # MemAvailable already excludes unreclaimable host pages, so the contract's
  # 384 MiB host reserve is only needed once: each launch requires the
  # validated spare headroom plus one guest, not a second full reserve.
  boot_headroom_mib=$((HOST_MEMORY_MIB - HOST_RESERVE_MIB - GUEST_COUNT * GUEST_MEMORY_MIB))
  available_kib=$(awk '/^MemAvailable:/ {print $2; exit}' /proc/meminfo)
  [ -n "$available_kib" ] && [ "$available_kib" -ge $(((boot_headroom_mib + GUEST_MEMORY_MIB) * 1024)) ] || fail "insufficient available host memory to start a Firecracker guest with the required headroom"
}

# Guests start one at a time: each launch re-checks the real memory reserve
# instead of racing the other guest for it. This serializes initial bootstrap
# only; it is not a fleet scheduler.
check_boot_memory
systemctl start canter-mysql-firecracker@1.service
mysql_1_result=$(sql_ready mysql-1 10.200.1.2)
check_boot_memory
systemctl start canter-mysql-firecracker@2.service
mysql_2_result=$(sql_ready mysql-2 10.200.2.2)

# `systemctl is-active` with multiple units is OR over their states, so each
# guest gets its own check before acceptance.
systemctl is-active --quiet canter-mysql-firecracker@1.service || fail "mysql-1 Firecracker service is not active"
systemctl is-active --quiet canter-mysql-firecracker@2.service || fail "mysql-2 Firecracker service is not active"

firecracker_count=$(pgrep -x firecracker 2>/dev/null | wc -l | tr -d '[:space:]')
[ "$firecracker_count" -eq 2 ] || fail "expected exactly two live Firecracker processes, found $firecracker_count"

validate_guest_process() {
  guest=$1
  expected_uid=$2
  expected_gid=$3
  netns=fc-mysql-$guest
  pid_count=$(pgrep -f "^/firecracker --id mysql-${guest} " 2>/dev/null | wc -l | tr -d '[:space:]')
  [ "$pid_count" -eq 1 ] || fail "expected exactly one live Firecracker process for mysql-$guest, found $pid_count"
  pid=$(pgrep -f "^/firecracker --id mysql-${guest} " 2>/dev/null | sed -n '1p')
  owner_uid=$(ps -o uid= -p "$pid" 2>/dev/null | tr -d '[:space:]')
  owner_gid=$(ps -o gid= -p "$pid" 2>/dev/null | tr -d '[:space:]')
  [ "$owner_uid" = "$expected_uid" ] || fail "mysql-$guest Firecracker uid is $owner_uid, expected $expected_uid"
  [ "$owner_gid" = "$expected_gid" ] || fail "mysql-$guest Firecracker gid is $owner_gid, expected $expected_gid"
  [ "$owner_uid" != 0 ] && [ "$owner_gid" != 0 ] || fail "mysql-$guest Firecracker is running with uid/gid zero"
  actual_netns=$(ip netns identify "$pid" 2>/dev/null || true)
  [ "$actual_netns" = "$netns" ] || fail "mysql-$guest Firecracker network namespace is $actual_netns, expected $netns"
  [ "$(readlink "/proc/$pid/ns/mnt")" != "$(readlink /proc/self/ns/mnt)" ] || fail "mysql-$guest Firecracker is not in a distinct mount namespace"
  cgroup_record=$(cat "/proc/$pid/cgroup")
  [ "$cgroup_record" = "0::/system.slice/canter-mysql-firecracker@$guest.service" ] || fail "mysql-$guest Firecracker cgroup is $cgroup_record"
  cgroup_dir=/sys/fs/cgroup${cgroup_record#0::}
  [ -d "$cgroup_dir" ] || fail "mysql-$guest Firecracker cgroup directory is missing"
  [ "$(cat "$cgroup_dir/memory.max")" = "$((SERVICE_MEMORY_MAX_MIB * 1024 * 1024))" ] || fail "mysql-$guest memory cgroup cap is incorrect"
  [ "$(cat "$cgroup_dir/cpu.max")" = "$((SERVICE_CPU_QUOTA_PERCENT * 1000)) 100000" ] || fail "mysql-$guest CPU cgroup cap is incorrect"
  [ "$(cat "$cgroup_dir/pids.max")" = 32 ] || fail "mysql-$guest pids cgroup cap is incorrect"
  open_file_limits=$(awk '$1 == "Max" && $2 == "open" && $3 == "files" { print $(NF-2) ":" $(NF-1); exit }' "/proc/$pid/limits")
  [ "$open_file_limits" = '128:128' ] || fail "mysql-$guest file-descriptor limits are $open_file_limits, expected 128:128"
  socket=$JAILER_BASE/firecracker/mysql-${guest}/root/run/firecracker.sock
  [ -S "$socket" ] || fail "mysql-$guest API socket is not inside the jail"
  [ -z "$(find "$socket" -perm -0002 -print -quit)" ] || fail "mysql-$guest API socket is world-writable"
  jail_binary=$JAILER_BASE/firecracker/mysql-${guest}/root/firecracker
  [ -f "$jail_binary" ] || fail "mysql-$guest Firecracker binary is missing from the jail"
  [ "$(stat -c '%u:%g' "$jail_binary")" = "$expected_uid:$expected_gid" ] || fail "mysql-$guest jailed Firecracker binary ownership is incorrect"
  [ -z "$(find "$jail_binary" -perm /0222 -print -quit)" ] || fail "mysql-$guest jailed Firecracker binary has a write permission bit"
}

validate_guest_process 1 "$MYSQL_1_UID" "$MYSQL_1_GID"
validate_guest_process 2 "$MYSQL_2_UID" "$MYSQL_2_GID"
[ "$(stat -c '%u:%g:%a' "$BUILD_DIR")" = '0:0:750' ] || fail "host artifact build directory is not root-only"

cat >"$STATE_DIR/acceptance.json" <<EOF_ACCEPTANCE
{"kvm":"read-write-and-kvm-ok","firecrackerVersion":"${FIRECRACKER_VERSION}","jailerVersion":"${FIRECRACKER_VERSION}","ubuntuSnapshot":"${UBUNTU_SNAPSHOT}","artifacts":{"firecracker":{"url":"${FIRECRACKER_URL}","sha256":"${FIRECRACKER_SHA256}"},"ubuntuRootfs":{"url":"${ROOTFS_URL}","sha256":"${ROOTFS_SHA256}"}},"packages":{"mysql-server-8.0":"${mysql_server_version}","linux-image-virtual":"${linux_image_virtual_version}"},"guestCount":2,"guestMemoryMiB":250,"guestVcpu":1,"isolation":{"jailer":true,"seccomp":"firecracker-default","serial":"8250.nr_uarts=0 and stdin/stdout null","networkNamespaces":true,"cpuQuotaPercent":${SERVICE_CPU_QUOTA_PERCENT},"memoryMaxMiB":${SERVICE_MEMORY_MAX_MIB},"tasksMax":32,"limitNOFILE":128},"mysql-1":{"address":"10.200.1.2:3306","query":"SELECT 1","result":${mysql_1_result},"jailUid":${MYSQL_1_UID},"jailGid":${MYSQL_1_GID},"jailRoot":"${JAILER_BASE}/firecracker/mysql-1/root","cgroup":"system.slice/canter-mysql-firecracker@1.service","netns":"fc-mysql-1"},"mysql-2":{"address":"10.200.2.2:3306","query":"SELECT 1","result":${mysql_2_result},"jailUid":${MYSQL_2_UID},"jailGid":${MYSQL_2_GID},"jailRoot":"${JAILER_BASE}/firecracker/mysql-2/root","cgroup":"system.slice/canter-mysql-firecracker@2.service","netns":"fc-mysql-2"}}
EOF_ACCEPTANCE
python3 -m json.tool "$STATE_DIR/acceptance.json" >/dev/null || fail "acceptance evidence is not valid JSON"
chmod 0640 "$STATE_DIR/acceptance.json"
log "live acceptance passed: two jailed KVM Firecracker guests each returned 1 for SELECT 1"
