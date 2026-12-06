package main

import (
	"bytes"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/canter0/canter/sdk"
)

func TestContractIsExactAndCheckedIn(t *testing.T) {
	want, err := BuildSystem()
	if err != nil {
		t.Fatal(err)
	}
	got, err := sdk.LoadSystem("system.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("system.yaml drifted from BuildSystem()\ngot:  %#v\nwant: %#v", got, want)
	}

	host := got.Spec.Constraints.Host
	if host.Class != "c1" || host.Count != 1 || host.MemoryMiB != 1024 || host.SystemReserve != 384 {
		t.Fatalf("unexpected host contract: %+v", host)
	}
	if len(got.Spec.Services) != 1 {
		t.Fatalf("got %d services, want one logical service", len(got.Spec.Services))
	}
	service := got.Spec.Services[0]
	if service.Engine != "mysql" || service.Isolation != "firecracker" || service.Instances != 2 || service.Resources.MemoryMiB != 250 || service.Resources.VCPU != 1 {
		t.Fatalf("unexpected MySQL contract: %+v", service)
	}
}

func TestCompiledGraphPreservesPlacementCapacityAndKVM(t *testing.T) {
	system, err := BuildSystem()
	if err != nil {
		t.Fatal(err)
	}
	graph, err := sdk.CompileSystem(system)
	if err != nil {
		t.Fatal(err)
	}
	if graph.Capacity.HostMemoryMiB != 1024 || graph.Capacity.SystemReserveMiB != 384 || graph.Capacity.GuestMemoryMiB != 500 || graph.Capacity.UnallocatedMemory != 140 {
		t.Fatalf("unexpected capacity: %+v", graph.Capacity)
	}

	guests := map[string]bool{}
	databases := map[string]bool{}
	for _, node := range graph.Nodes {
		switch node.Kind {
		case "runtime.microvm":
			if node.Placement != "compute/host-1" || node.Resources.MemoryMiB != 250 || node.Resources.VCPU != 1 || node.Properties["isolation"] != "firecracker" {
				t.Fatalf("bad microVM node: %+v", node)
			}
			guests[node.ID] = true
		case "database.mysql":
			if node.Properties["readiness"] != "mysql:3306" || node.Properties["networking"] != "isolated-tap" {
				t.Fatalf("bad database node: %+v", node)
			}
			databases[node.ID] = true
		}
	}
	if len(guests) != 2 || !guests["microvm/mysql-1"] || !guests["microvm/mysql-2"] {
		t.Fatalf("unexpected guests: %v", guests)
	}
	if len(databases) != 2 {
		t.Fatalf("got %d database instances, want 2", len(databases))
	}
	if len(graph.Invariants) == 0 || graph.Invariants[0] != (sdk.Invariant{Kind: "host.capability", Subject: "compute/host-1", Value: "kvm"}) {
		t.Fatalf("missing KVM invariant: %+v", graph.Invariants)
	}
}

func TestRendererMatchesCheckedInSandbox(t *testing.T) {
	want, err := RenderSandbox()
	if err != nil {
		t.Fatal(err)
	}
	got, err := sdk.LoadSpec("canter.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatal("canter.yaml drifted; rerun the renderer")
	}
	if got.Spec.Compute.Class != "c1" || got.Spec.Compute.Replicas != 1 || got.Spec.Policy.MaxReplicas != 1 {
		t.Fatalf("rendered Sandbox can allocate more than the one contracted c1 host: %+v", got.Spec)
	}
}

func TestBootstrapHasExactFirecrackerGuestsAndNetworks(t *testing.T) {
	bootstrap := mustBootstrap(t)
	for _, fragment := range []string{
		"HOST_MEMORY_MIB=1024",
		"HOST_RESERVE_MIB=384",
		"GUEST_COUNT=2",
		"GUEST_MEMORY_MIB=250",
		"GUEST_VCPU=1",
		`"vcpu_count": ${GUEST_VCPU}`,
		`"mem_size_mib": ${GUEST_MEMORY_MIB}`,
		"write_config 1 tap-mysql-1 10.200.1.2 06:00:ac:10:00:01",
		"write_config 2 tap-mysql-2 10.200.2.2 06:00:ac:10:00:02",
		`"path_on_host": "/rootfs.ext4"`,
		"prepare_jail 1 \"$MYSQL_1_UID\" \"$MYSQL_1_GID\"",
		"prepare_jail 2 \"$MYSQL_2_UID\" \"$MYSQL_2_GID\"",
	} {
		if !strings.Contains(bootstrap, fragment) {
			t.Errorf("bootstrap is missing %q", fragment)
		}
	}
	lower := strings.ToLower(bootstrap)
	if strings.Contains(lower, "apt-get install mariadb") || strings.Contains(lower, "mariadbd") || strings.Contains(lower, "qemu") || strings.Contains(lower, "docker") {
		t.Fatal("bootstrap contains a forbidden substitute runtime or database")
	}
}

func TestBootstrapUsesMatchedJailerWithLeastPrivilege(t *testing.T) {
	bootstrap := mustBootstrap(t)
	for _, fragment := range []string{
		"install -m 0555 \"$BUILD_DIR/release-v${FIRECRACKER_VERSION}-x86_64/firecracker-v${FIRECRACKER_VERSION}-x86_64\" /usr/local/bin/firecracker",
		"install -m 0555 \"$BUILD_DIR/release-v${FIRECRACKER_VERSION}-x86_64/jailer-v${FIRECRACKER_VERSION}-x86_64\" /usr/local/bin/jailer",
		`[ "$firecracker_version" = "Firecracker v${FIRECRACKER_VERSION}" ]`,
		`[ "$jailer_version" = "Jailer v${FIRECRACKER_VERSION}" ]`,
		"create_jailer_user 1",
		"create_jailer_user 2",
		"[ \"$MYSQL_1_UID\" != \"$MYSQL_2_UID\" ]",
		"[ \"$MYSQL_1_GID\" != \"$MYSQL_2_GID\" ]",
		"jailer accounts must not use uid/gid zero",
		"--exec-file /usr/local/bin/firecracker",
		"--cgroup-version 2",
		"--chroot-base-dir /srv/jailer",
		"--resource-limit no-file=128",
		"jailer input path $jail_path is not root-owned and unwritable",
		"network namespace directory is not root-owned and unwritable",
		"exec /usr/local/bin/jailer",
		"[ \"$owner_gid\" = \"$expected_gid\" ]",
		"mysql-$guest Firecracker is running with uid/gid zero",
		"validate_guest_process 1 \"$MYSQL_1_UID\" \"$MYSQL_1_GID\"",
		"validate_guest_process 2 \"$MYSQL_2_UID\" \"$MYSQL_2_GID\"",
		"distinct mount namespace",
		"memory cgroup cap is incorrect",
		"CPU cgroup cap is incorrect",
		"pids cgroup cap is incorrect",
		"file-descriptor limits are $open_file_limits",
		"API socket is not inside the jail",
		"API socket is world-writable",
		"jailed Firecracker binary ownership is incorrect",
		"find \"$jail_binary\" -perm /0222",
		"jailed Firecracker binary has a write permission bit",
		"host artifact build directory is not root-only",
		`"jailRoot":"${JAILER_BASE}/firecracker/mysql-1/root"`,
		`"cgroup":"system.slice/canter-mysql-firecracker@2.service"`,
	} {
		if !strings.Contains(bootstrap, fragment) {
			t.Errorf("bootstrap is missing jailer hardening fragment %q", fragment)
		}
	}
	for _, forbidden := range []string{
		"ExecStart=/usr/local/bin/firecracker",
		"--no-seccomp",
		"--seccomp-filter",
		"--daemonize",
		"--new-pid-ns",
	} {
		if strings.Contains(bootstrap, forbidden) {
			t.Fatalf("bootstrap contains forbidden jailer/Firecracker weakening %q", forbidden)
		}
	}
}

func TestBootstrapUsesPerGuestNetworkNamespaces(t *testing.T) {
	bootstrap := mustBootstrap(t)
	for _, fragment := range []string{
		`ip netns add "$netns"`,
		`ip tuntap add dev "$tap" mode tap user "$owner_user" group "$owner_group"`,
		`ip link set dev "$tap" netns "$netns"`,
		`ip netns exec "$netns" ip address add "$host_cidr" dev "$tap"`,
		`ip netns exec "$netns" ip link set "$tap" up`,
		`--netns "/run/netns/fc-mysql-$guest"`,
		"create_netns_tap 1 tap-mysql-1 10.200.1.1/30 fc-mysql-1 fc-mysql-1",
		"create_netns_tap 2 tap-mysql-2 10.200.2.1/30 fc-mysql-2 fc-mysql-2",
		`ip netns identify "$pid"`,
	} {
		if !strings.Contains(bootstrap, fragment) {
			t.Errorf("bootstrap is missing network namespace fragment %q", fragment)
		}
	}
	createAt := strings.Index(bootstrap, `ip tuntap add dev "$tap"`)
	moveAt := strings.Index(bootstrap, `ip link set dev "$tap" netns "$netns"`)
	addressAt := strings.Index(bootstrap, `ip netns exec "$netns" ip address add`)
	if createAt < 0 || moveAt <= createAt || addressAt <= moveAt {
		t.Fatalf("TAP creation, netns move, and in-netns addressing are out of order: create=%d move=%d address=%d", createAt, moveAt, addressAt)
	}
	if !strings.Contains(bootstrap, `MYSQL_PWD="$MYSQL_READINESS_PASSWORD" ip netns exec "$netns" mysql --protocol=TCP`) {
		t.Fatal("host-side MySQL readiness does not execute inside the per-guest network namespace")
	}
}

func TestBootstrapHasSystemdCgroupAndSerialBounds(t *testing.T) {
	if guestMemoryMiB+70 != 320 || guestVCPU*100 != 100 || 2*(guestMemoryMiB+70)+hostReserveMiB != hostMemoryMiB {
		t.Fatal("cgroup derivation no longer matches the fixed 320 MiB/100% per-guest contract")
	}
	bootstrap := mustBootstrap(t)
	for _, fragment := range []string{
		"Slice=system.slice",
		"FIRECRACKER_HOST_OVERHEAD_MIB=70",
		"SERVICE_MEMORY_MAX_MIB=$((GUEST_MEMORY_MIB + FIRECRACKER_HOST_OVERHEAD_MIB))",
		"SERVICE_CPU_QUOTA_PERCENT=$((GUEST_VCPU * 100))",
		"CPUQuota=${SERVICE_CPU_QUOTA_PERCENT}%",
		"MemoryMax=${SERVICE_MEMORY_MAX_MIB}M",
		"TasksMax=32",
		"LimitNOFILE=128",
		"KillMode=control-group",
		"StandardInput=null",
		"StandardOutput=null",
		"8250.nr_uarts=0",
		"SERVICE_MEMORY_MAX_MIB * GUEST_COUNT + HOST_RESERVE_MIB",
	} {
		if !strings.Contains(bootstrap, fragment) {
			t.Errorf("bootstrap is missing cgroup/serial bound %q", fragment)
		}
	}
	for _, forbidden := range []string{"console=ttyS0", "--enable-pci"} {
		if strings.Contains(bootstrap, forbidden) {
			t.Fatalf("bootstrap contains forbidden serial/PCI exposure %q", forbidden)
		}
	}
	if !strings.Contains(bootstrap, "pci=off") {
		t.Fatal("guest kernel does not keep PCI disabled")
	}
}

func TestBootstrapFailsClosedOnKVMBeforeArtifacts(t *testing.T) {
	bootstrap := mustBootstrap(t)
	gate := `if [ ! -r /dev/kvm ] || [ ! -w /dev/kvm ]; then`
	gateAt := strings.Index(bootstrap, gate)
	ioctlAt := strings.Index(bootstrap, "KVM_GET_API_VERSION")
	aptAt := strings.Index(bootstrap, "apt-get update")
	downloadAt := strings.Index(bootstrap, "curl --fail --location")
	if gateAt < 0 || downloadAt < 0 || gateAt > downloadAt {
		t.Fatalf("read/write KVM gate must precede artifact downloads (gate=%d download=%d)", gateAt, downloadAt)
	}
	if ioctlAt < 0 || aptAt < 0 || ioctlAt < gateAt || ioctlAt > aptAt {
		t.Fatalf("real KVM ioctl check must sit between the readability gate and apt (gate=%d ioctl=%d apt=%d)", gateAt, ioctlAt, aptAt)
	}
	for _, fragment := range []string{"KVM_CREATE_VM", "cannot create a KVM VM on this host", "nested KVM unavailable", "kvm-ok", "SHA-256 mismatch", "expected exactly two live Firecracker processes"} {
		if !strings.Contains(bootstrap, fragment) {
			t.Errorf("bootstrap is missing fail-closed check %q", fragment)
		}
	}
}

func TestBootstrapSerializesGuestBootWithMemoryGates(t *testing.T) {
	bootstrap := mustBootstrap(t)
	if strings.Contains(bootstrap, "systemctl start canter-mysql-firecracker@1.service canter-mysql-firecracker@2.service") {
		t.Fatal("guests are still started concurrently")
	}
	order := []string{
		"check_boot_memory\nsystemctl start canter-mysql-firecracker@1.service",
		"mysql_1_result=$(sql_ready mysql-1 10.200.1.2)",
		"check_boot_memory\nsystemctl start canter-mysql-firecracker@2.service",
		"mysql_2_result=$(sql_ready mysql-2 10.200.2.2)",
	}
	pos := -1
	for _, fragment := range order {
		at := strings.Index(bootstrap, fragment)
		if at < 0 || at <= pos {
			t.Fatalf("bootstrap boot ordering broken at %q", fragment)
		}
		pos = at
	}
	if !strings.Contains(bootstrap, "MemAvailable:") || !strings.Contains(bootstrap, "boot_headroom_mib=$((HOST_MEMORY_MIB - HOST_RESERVE_MIB - GUEST_COUNT * GUEST_MEMORY_MIB))") || !strings.Contains(bootstrap, "boot_headroom_mib + GUEST_MEMORY_MIB") || !strings.Contains(bootstrap, "required headroom") {
		t.Fatal("boot memory gate does not check the contract headroom")
	}
	for _, unit := range []string{"canter-mysql-firecracker@1.service", "canter-mysql-firecracker@2.service"} {
		if !strings.Contains(bootstrap, "systemctl is-active --quiet "+unit+" || fail") {
			t.Fatalf("missing per-unit active check for %s", unit)
		}
	}
}

func TestBootstrapExecutesTwoRealSQLReadinessChecks(t *testing.T) {
	bootstrap := mustBootstrap(t)
	if !strings.Contains(bootstrap, "mysql --protocol=TCP") || !strings.Contains(bootstrap, "--execute='SELECT 1'") {
		t.Fatal("readiness is not implemented with a real host-side MySQL SELECT 1")
	}
	calls := regexp.MustCompile(`(?m)^mysql_[12]_result=\$\(sql_ready mysql-[12] 10\.200\.[12]\.2\)$`).FindAllString(bootstrap, -1)
	if len(calls) != 2 {
		t.Fatalf("got %d explicit SQL readiness checks, want 2: %q", len(calls), calls)
	}
	if calls[0] == calls[1] {
		t.Fatal("SQL readiness checks do not target distinct guests")
	}
}

func TestBootstrapRefreshesSnapshotAndRecordsPackageVersions(t *testing.T) {
	bootstrap := mustBootstrap(t)
	for _, fragment := range []string{
		"UBUNTU_SNAPSHOT=20261206T000000Z",
		"MYSQL_SERVER_VERSION='8.0.46-0ubuntu0.24.04.5'",
		"LINUX_IMAGE_VIRTUAL_VERSION='6.8.0-155.155'",
		`find "$ROOT_TREE/etc/apt/sources.list.d" -mindepth 1 -maxdepth 1 \( -type f -o -type l \) \( -name '*.list' -o -name '*.sources' \) -delete`,
		"apt-get dist-upgrade -y --no-install-recommends",
		"dpkg-query -W -f='${Version}' mysql-server-8.0",
		"dpkg-query -W -f='${Version}' linux-image-virtual",
		"expected pinned snapshot version $MYSQL_SERVER_VERSION",
		"expected pinned snapshot version $LINUX_IMAGE_VIRTUAL_VERSION",
		`"ubuntuSnapshot":"${UBUNTU_SNAPSHOT}"`,
		`"mysql-server-8.0":"${mysql_server_version}"`,
		`"linux-image-virtual":"${linux_image_virtual_version}"`,
	} {
		if !strings.Contains(bootstrap, fragment) {
			t.Errorf("bootstrap is missing snapshot/package evidence fragment %q", fragment)
		}
	}
}

func TestPinnedArtifactDigestsAreSHA256(t *testing.T) {
	for name, digest := range map[string]string{
		"firecracker": firecrackerSHA256,
		"rootfs":      rootfsSHA256,
	} {
		decoded, err := hex.DecodeString(digest)
		if err != nil || len(decoded) != 32 {
			t.Errorf("%s digest is not SHA-256: %q", name, digest)
		}
	}
}

func TestPinnedFirecrackerReleaseIsFixedAndMatched(t *testing.T) {
	if firecrackerVersion != "1.18.0" {
		t.Fatalf("CAN-23 target is fixed stable Firecracker 1.18.0, got %s", firecrackerVersion)
	}
	wantURL := "https://github.com/firecracker-microvm/firecracker/releases/download/v1.18.0/firecracker-v1.18.0-x86_64.tgz"
	if firecrackerURL != wantURL {
		t.Fatalf("Firecracker URL drifted\n got: %s\nwant: %s", firecrackerURL, wantURL)
	}
	const upstreamSHA256 = "1ac8eec866dd5eea14efecf6323e22b23eea24054545338a5b34bc5bca6623cd"
	if firecrackerSHA256 != upstreamSHA256 {
		t.Fatalf("Firecracker SHA-256 does not match the upstream v1.18.0 checksum asset: %s", firecrackerSHA256)
	}
	bootstrap := mustBootstrap(t)
	if !strings.Contains(bootstrap, `"jailerVersion":"${FIRECRACKER_VERSION}"`) {
		t.Fatal("acceptance evidence does not record that the jailer matches the Firecracker version")
	}
}

func TestSecurityPinLintIsTimeGated(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not available")
	}
	script := filepath.Join("..", "..", "scripts", "canter-ci-firecracker-pins.py")
	info, err := os.Stat(script)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&0o111 == 0 {
		t.Fatal("canter-ci-firecracker-pins.py is not executable")
	}

	good := exec.Command(python, script, "--now", "2026-12-06T20:00:00Z")
	if output, err := good.CombinedOutput(); err != nil {
		t.Fatalf("security pin lint failed with a current clock: %v\n%s", err, output)
	}
	stale := exec.Command(python, script, "--now", "2027-02-01T00:00:00Z")
	output, err := stale.CombinedOutput()
	if err == nil {
		t.Fatalf("security pin lint unexpectedly accepted a stale snapshot: %s", output)
	}
	if !strings.Contains(string(output), "57 days old") || !strings.Contains(string(output), "within 45 days") {
		t.Fatalf("security pin lint did not report the stale snapshot clearly: %s", output)
	}
}

func TestBootstrapIsPOSIXShellSyntax(t *testing.T) {
	bootstrap := mustBootstrap(t)
	for _, shell := range []string{"/bin/sh", "bash"} {
		cmd := exec.Command(shell, "-n")
		cmd.Stdin = strings.NewReader(bootstrap)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s -n failed: %v\n%s", shell, err, output)
		}
	}
}

func TestEmbeddedJailerStarterIsPOSIXShellSyntax(t *testing.T) {
	bootstrap := mustBootstrap(t)
	marker := "cat >\"$STARTER_DIR/start-jailed\" <<'EOF_START_JAILED'\n"
	startAt := strings.Index(bootstrap, marker)
	if startAt < 0 {
		t.Fatal("embedded jailer starter here-document is missing")
	}
	body := bootstrap[startAt+len(marker):]
	endAt := strings.Index(body, "\nEOF_START_JAILED")
	if endAt < 0 {
		t.Fatal("embedded jailer starter here-document is unterminated")
	}
	starter := body[:endAt] + "\n"
	for _, shell := range []string{"/bin/sh", "bash"} {
		cmd := exec.Command(shell, "-n")
		cmd.Stdin = strings.NewReader(starter)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("jailer starter %s -n failed: %v\n%s", shell, err, output)
		}
	}
}

func TestCommandsAreDeterministic(t *testing.T) {
	var first, second bytes.Buffer
	old := os.Stdout
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = write
	if err := run([]string{"compile"}); err != nil {
		t.Fatal(err)
	}
	_ = write.Close()
	_, _ = first.ReadFrom(read)
	os.Stdout = old

	read, write, err = os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = write
	if err := run([]string{"compile"}); err != nil {
		t.Fatal(err)
	}
	_ = write.Close()
	_, _ = second.ReadFrom(read)
	os.Stdout = old
	if !bytes.Equal(first.Bytes(), second.Bytes()) {
		t.Fatal("compile output is not deterministic")
	}
}

func mustBootstrap(t *testing.T) string {
	t.Helper()
	spec, err := RenderSandbox()
	if err != nil {
		t.Fatal(err)
	}
	return spec.Spec.Compute.Bootstrap
}
