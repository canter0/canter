# Black-box Firecracker MySQL pair

This example uses Canter's higher-level `sdk.System` builder to describe one logical Oracle MySQL service with two instances. It deterministically lowers that contract into the one-host `Sandbox` accepted by the current deployment client. The host bootstrap builds and starts two real Firecracker microVMs through the matching upstream jailer. It does not use containers, QEMU, MariaDB, stand-in processes, or synthetic readiness receipts.

The fixed capacity budget is:

| Resource | Contract |
| --- | ---: |
| Hosts | exactly 1 c1 |
| Nominal host memory | 1024 MiB |
| Host reserve | 384 MiB |
| Firecracker guests | exactly 2 |
| Each guest | 250 MiB, 1 vCPU |
| Unallocated contract memory | 140 MiB |

Each guest has its own writable ext4 root disk, MAC address, TAP device, network namespace, jailer uid/gid, chroot, and unbridged `/30` network (`10.200.1.0/30` and `10.200.2.0/30`). Oracle MySQL is installed from a timestamped, signed Ubuntu Noble snapshot and configured for a 250 MiB VM. The bootstrap succeeds only after the host's real MySQL client obtains `1` from `SELECT 1` over TCP from both guests; because the TAP devices are not in the host's initial network namespace, those client probes run through `ip netns exec`.

> Live result on 2026-08-28: the selected `c1` substrate did not expose `/dev/kvm`. The host rejected the deployment before downloading artifacts, Canter recorded a failed proof, and the host was destroyed. The generated code passed structural acceptance, but the two live MySQL guests remain unverified on this compute class. The jailer/network-namespace hardening added for CAN-23 still requires a fresh disposable x86_64 KVM acceptance run. See [`docs/firecracker-acceptance.md`](../../docs/firecracker-acceptance.md).

## Artifacts and trust boundary

The renderer pins Firecracker `v1.18.0` by HTTPS URL and SHA-256. The pinned digest is the upstream `firecracker-v1.18.0-x86_64.tgz.sha256.txt` release-asset value and was independently measured against the downloaded archive. The bootstrap installs both `firecracker` and the matching `jailer` from that one archive, verifies the archive digest before extraction, and then requires each installed binary to report exactly version `1.18.0` before use.

The Ubuntu Noble minimal root tree is pinned to `release-20261203` by HTTPS URL and SHA-256. Guest package resolution is pinned to `snapshot.ubuntu.com/ubuntu/20261206T000000Z`; apt verifies signed Release metadata and package hashes. The bootstrap removes the base image's floating archive entries, performs a snapshot `dist-upgrade` before installing `mysql-server`, `linux-image-virtual`, and the initramfs, and then requires exactly `mysql-server-8.0` `8.0.46-0ubuntu0.24.04.5` plus `linux-image-virtual` `6.8.0-155.155`. It records those resulting package versions in the host acceptance artifact. Host packages come from the signed repositories configured in the selected Ubuntu image.

`scripts/canter-ci-firecracker-pins.py` is the deliberately time-dependent maintenance gate. It validates the fixed-runtime floor, exact artifact URL shape, digest shape, CAN-23 snapshot floor, exact measured package pins, and fails when the embedded Ubuntu snapshot is more than 45 days old. The repository's existing `test_canter_ci_*.py` CI discovery pattern runs its real-clock check through `scripts/test_canter_ci_firecracker_pins.py`; it can also be run directly in release preparation with:

```sh
python3 ./scripts/canter-ci-firecracker-pins.py
```

The `--now` flag exists only for deterministic tests of that lint; production checks use the real clock.

Before downloads, the bootstrap requires x86-64, Ubuntu 24.04, the nominal 1024 MiB c1 memory envelope, and both read and write access to `/dev/kvm`. It then requires a real KVM VM-creation ioctl and `kvm-ok`; actual Firecracker startup is the final KVM test. Missing nested virtualization therefore exits nonzero before Canter can write a successful boot proof.

There is one platform limitation: the current Canter `Sandbox` contract and image resolver accept an image alias, not an immutable image ID. The generated spec therefore requests `ubuntu-24.04`, and bootstrap rejects any host that is not Ubuntu 24.04, but provider-side host-image selection is not content-addressed. All artifacts downloaded by bootstrap are pinned or resolved through the timestamped signed snapshot.

## Runtime isolation

The bootstrap creates one dedicated system user and group per guest. It does not reuse `root` or `nobody`. Each jail is below `/srv/jailer/firecracker/mysql-N/root`; the kernel, initramfs, configuration, and root disk are copied into that jail. The root disk is owned by the guest's dedicated uid/gid with mode `0600`; the kernel, initramfs, and configuration are read-only. The host artifact build directory remains root-only and is outside the jail. Firecracker's default seccomp filter remains enabled: neither `--no-seccomp` nor a weaker custom filter is used.

The jailer joins a per-guest network namespace before exec. The TAP is created, moved into that namespace, and addressed only inside the namespace. The guest keeps its separate `/30` and receives no default route. The bootstrap verifies that each live Firecracker process has the expected unprivileged uid, is in the expected named network namespace, is in a distinct mount namespace, and has its API socket inside the jail without world-write permission.

The systemd service runs the jailer in the foreground, so the jailer's exec into Firecracker preserves the service main PID. `Slice=system.slice` is explicit so the jailer's `--parent-cgroup` and bootstrap validation use the real service cgroup rather than systemd's generated template-instance slice. `KillMode=control-group` is explicit. Resource bounds are enforced with cgroup v2: one guest vCPU maps to `CPUQuota=100%`; `MemoryMax` is 250 MiB of guest RAM plus a 70 MiB VMM/overhead allowance (320 MiB per guest), so two maximum-sized guests plus the 384 MiB host reserve do not exceed the 1024 MiB contract; `TasksMax=32` and `LimitNOFILE=128` are conservative upper bounds for this fixed shape. Before accepting the guests, bootstrap reads each live process cgroup plus its `memory.max`, `cpu.max`, `pids.max`, and open-file rlimit rather than treating the unit file alone as evidence. These caps must be compared with measured x86_64 usage during the required live acceptance run and must not be loosened merely to make an undersized host pass.

The production guest command line contains no `console=ttyS0` and includes `8250.nr_uarts=0`. Service stdin and stdout are additionally `null`, so even a malicious guest that reactivates or directly writes the emulated serial device cannot make journald or the host store unbounded serial output. Firecracker/jailer diagnostics remain on stderr. Acceptance uses real SQL and unit/process state, never serial output.

## Build, compile, and render

Run every command from the repository root:

```sh
go build -o ./examples/blackbox-firecracker-mysql/blackbox-firecracker-mysql ./examples/blackbox-firecracker-mysql

./examples/blackbox-firecracker-mysql/blackbox-firecracker-mysql contract > ./examples/blackbox-firecracker-mysql/system.yaml

go run ./cmd/canter compile \
  --file ./examples/blackbox-firecracker-mysql/system.yaml \
  > ./examples/blackbox-firecracker-mysql/execution-graph.json

./examples/blackbox-firecracker-mysql/blackbox-firecracker-mysql render \
  --output ./examples/blackbox-firecracker-mysql/canter.yaml
```

`system.go` is the SDK-facing source of truth. `system.yaml` and `canter.yaml` are checked-in deterministic renderings. The application also has a `compile` subcommand that invokes `sdk.CompileSystem` directly:

```sh
./examples/blackbox-firecracker-mysql/blackbox-firecracker-mysql compile
```

## Local structural tests

These checks do not require Linux, KVM, cloud credentials, or a deployment:

```sh
gofmt -w ./examples/blackbox-firecracker-mysql/*.go
bash -n ./examples/blackbox-firecracker-mysql/bootstrap.sh
python3 ./scripts/canter-ci-firecracker-pins.py
go test ./examples/blackbox-firecracker-mysql
go vet ./examples/blackbox-firecracker-mysql
```

They validate contract/golden-file drift, the compiled graph and capacity, the KVM invariant and pre-download gate, exact Firecracker memory/vCPU settings, matching Firecracker/jailer pins, jailer/chroot/netns/cgroup/serial hardening, distinct disks/TAP networks, pinned digest shape, POSIX and Bash shell syntax, two explicit in-netns host-side SQL checks, and deterministic behavior of the 45-day snapshot lint.

## Live acceptance

Live acceptance requires Canter credentials plus a c1 provider flavor that is nominally 1024 MiB, runs x86-64 Ubuntu 24.04, and exposes usable nested KVM as a readable and writable `/dev/kvm`. Do not treat the local tests as proof that a provider supports nested virtualization, and do not treat an aarch64 emulation or Lima run as x86_64 acceptance.

Probe and create an M1 checkpoint before deployment:

```sh
go run ./cmd/canter probe

go run ./cmd/canter checkpoint \
  --file ./examples/blackbox-firecracker-mysql/canter.yaml \
  --message 'compiled exact one-host/two-Firecracker MySQL contract'
```

Review the provider plan, then deploy. Rootfs construction installs and upgrades MySQL and a kernel, so use a longer timeout than the CLI default:

```sh
go run ./cmd/canter plan \
  --file ./examples/blackbox-firecracker-mysql/canter.yaml

go run ./cmd/canter apply \
  --file ./examples/blackbox-firecracker-mysql/canter.yaml \
  --timeout 30m
```

`canter apply` returns success only after bootstrap exits zero. Bootstrap cannot exit zero until both live guests returned `1` for `SELECT 1`; only then does the SDK accept the boot proof and write the apply receipt under `systems/blackbox-firecracker-mysql/receipts/`. On the host, the detailed causal acceptance record is `/var/lib/canter-firecracker-mysql/acceptance.json`. It is created only from the two captured SQL results and records the exact upstream artifact URLs/digests, package versions, jailer uid/gid, netns names, and configured cgroup/serial isolation. It is not a substitute for the SDK's M1 proof/receipt.

A complete CAN-23 acceptance run must additionally inspect the live process table, process cgroup, memory/CPU/tasks/file-descriptor limits, jail mount namespace, jail root ownership, network namespace/TAP presence, package versions, and artifact hashes. It must confirm that no Firecracker process runs as root and must record service cleanup plus post-run provider inventory.

Check lifecycle state:

```sh
go run ./cmd/canter status \
  --file ./examples/blackbox-firecracker-mysql/canter.yaml
```

Destroy the single host and persist the destroyed M1 state/receipt:

```sh
go run ./cmd/canter destroy \
  --file ./examples/blackbox-firecracker-mysql/canter.yaml \
  --yes
```

If nested KVM is unavailable, apply fails with an explicit `nested KVM unavailable` bootstrap error and cannot claim readiness. The host may remain recorded in Canter's `creating` state after a failed bootstrap; use the same `destroy --yes` command to clean it up.
