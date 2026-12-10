package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/canter0/canter/internal/runtime/driver"
	"github.com/canter0/canter/sdk"
)

type fakeNodeControl struct {
	acked         string
	observed      sdk.ObservedRelease
	snapshot      sdk.NodeSnapshot
	artifact      []byte
	artifactReads int
}

func (f *fakeNodeControl) Snapshot(context.Context) (sdk.NodeSnapshot, error) {
	return f.snapshot, nil
}
func (f *fakeNodeControl) Artifact(context.Context, string) ([]byte, error) {
	f.artifactReads++
	return append([]byte(nil), f.artifact...), nil
}
func (f *fakeNodeControl) PutObserved(_ context.Context, observed sdk.ObservedRelease) error {
	f.observed = observed
	return nil
}
func (f *fakeNodeControl) AckControl(_ context.Context, id string) error { f.acked = id; return nil }
func (f *fakeNodeControl) PutRuntimeActionResult(context.Context, string, sdk.RuntimeActionResult) error {
	return nil
}

func archive(t *testing.T, name string, mode int64, content string) []byte {
	t.Helper()
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func archiveHeaders(t *testing.T, headers ...tar.Header) []byte {
	t.Helper()
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	tw := tar.NewWriter(gz)
	for i := range headers {
		if err := tw.WriteHeader(&headers[i]); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

type testHTTPStatusError struct{ code int }

func (e testHTTPStatusError) Error() string   { return fmt.Sprintf("status %d", e.code) }
func (e testHTTPStatusError) StatusCode() int { return e.code }

type watchFallbackControl struct {
	fakeNodeControl
	snapshots atomic.Int32
}

func (f *watchFallbackControl) Watch(context.Context, string) (sdk.NodeSnapshot, string, bool, error) {
	return sdk.NodeSnapshot{}, "", false, testHTTPStatusError{code: http.StatusNotFound}
}
func (f *watchFallbackControl) Snapshot(ctx context.Context) (sdk.NodeSnapshot, error) {
	f.snapshots.Add(1)
	return f.fakeNodeControl.Snapshot(ctx)
}

func TestNodeRunFallsBackToPollingWhenWatchIsUnsupported(t *testing.T) {
	control := &watchFallbackControl{fakeNodeControl: fakeNodeControl{snapshot: sdk.NodeSnapshot{SchemaVersion: "v1", System: "api"}}}
	n := &node{control: control, system: "api", publicPort: 8080, inflight: make(map[string]int), drivers: driver.NewRegistry()}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(30*time.Millisecond, cancel)
	if err := n.run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("run err=%v", err)
	}
	if control.snapshots.Load() < 1 {
		t.Fatal("polling fallback did not reconcile from snapshots")
	}
}

type watchPushControl struct {
	fakeNodeControl
	watches   atomic.Int32
	snapshots atomic.Int32
}

func (f *watchPushControl) Watch(ctx context.Context, since string) (sdk.NodeSnapshot, string, bool, error) {
	if f.watches.Add(1) == 1 {
		return sdk.NodeSnapshot{SchemaVersion: "v1", System: "api", Generation: "one"}, "one", true, nil
	}
	<-ctx.Done()
	return sdk.NodeSnapshot{}, since, false, ctx.Err()
}
func (f *watchPushControl) Snapshot(ctx context.Context) (sdk.NodeSnapshot, error) {
	f.snapshots.Add(1)
	return f.fakeNodeControl.Snapshot(ctx)
}

func TestNodeRunReconcilesSnapshotReturnedByWatch(t *testing.T) {
	control := &watchPushControl{}
	n := &node{control: control, system: "api", publicPort: 8080, inflight: make(map[string]int), drivers: driver.NewRegistry()}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(30*time.Millisecond, cancel)
	if err := n.run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("run err=%v", err)
	}
	if control.watches.Load() < 2 {
		t.Fatalf("watch did not continue after first snapshot: watches=%d", control.watches.Load())
	}
	if control.snapshots.Load() != 0 {
		t.Fatalf("watch-driven reconcile refetched snapshot %d times", control.snapshots.Load())
	}
}

func TestRouteSwitchDrainsPreviousTarget(t *testing.T) {
	n := &node{inflight: make(map[string]int)}
	n.setTargets([]string{"http://old"})
	target, release := n.acquireTarget()
	if target != "http://old" {
		t.Fatalf("target=%q", target)
	}
	n.setTargets([]string{"http://new"})
	var drained atomic.Bool
	go func() {
		n.waitForDrain(t.Context(), "http://old", time.Second)
		drained.Store(true)
	}()
	time.Sleep(30 * time.Millisecond)
	if drained.Load() {
		t.Fatal("old target drained while a request was still active")
	}
	release()
	deadline := time.Now().Add(time.Second)
	for !drained.Load() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !drained.Load() {
		t.Fatal("old target did not drain")
	}
	newTarget, done := n.acquireTarget()
	done()
	if newTarget != "http://new" {
		t.Fatalf("new target=%q", newTarget)
	}
}

func TestRouteSelectionBalancesAcrossReadyReplicas(t *testing.T) {
	n := &node{inflight: make(map[string]int)}
	n.setTargets([]string{"http://one", "http://two", "http://three"})
	want := []string{"http://one", "http://two", "http://three", "http://one"}
	for index, expected := range want {
		target, done := n.acquireTarget()
		done()
		if target != expected {
			t.Fatalf("request %d target=%q want=%q", index, target, expected)
		}
	}
}

func TestObservedReleaseReportsEveryReadyReplica(t *testing.T) {
	n := &node{system: "api", publicPort: 8080, active: []*process{
		{cmd: &exec.Cmd{Process: &os.Process{Pid: 101}}, version: "v1", port: 18080},
		{cmd: &exec.Cmd{Process: &os.Process{Pid: 102}}, version: "v1", port: 18081},
	}}
	observed := n.observed(sdk.ReleaseManifest{Version: "v1", Replicas: 2}, "running", true, "")
	if observed.DesiredReplicas != 2 || observed.ReadyReplicas != 2 || len(observed.ReplicaPIDs) != 2 || !observed.Healthy {
		t.Fatalf("observed=%#v", observed)
	}
}

func TestReplicaLogsStopGrowingAtConfiguredLimit(t *testing.T) {
	file, err := os.Create(filepath.Join(t.TempDir(), "application.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	writer := replicaLogWriter{mu: &sync.Mutex{}, file: file}
	want := bytes.Repeat([]byte("x"), maxReplicaLogBytes+17)
	n, err := writer.Write(want)
	if err != nil || n != len(want) {
		t.Fatalf("Write()=(%d, %v), want full input accepted", n, err)
	}
	n, err = writer.Write([]byte("later"))
	if err != nil || n != len("later") {
		t.Fatalf("Write after limit=(%d, %v)", n, err)
	}
	info, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != maxReplicaLogBytes {
		t.Fatalf("log size=%d, want %d", info.Size(), maxReplicaLogBytes)
	}
}

func TestReconcileReleaseFleetStartsAndRoutesExactReplicaCount(t *testing.T) {
	var nextPID atomic.Int32
	nextPID.Store(200)
	n := &node{inflight: make(map[string]int)}
	n.startReplica = func(_ context.Context, desired sdk.ReleaseManifest, port int) (*process, error) {
		pid := nextPID.Add(1)
		return &process{cmd: &exec.Cmd{Process: &os.Process{Pid: int(pid)}}, version: desired.Version, identity: releaseApplyIdentity(desired, nil), port: port, done: make(chan struct{})}, nil
	}
	desired := sdk.ReleaseManifest{Version: "release-two", Command: []string{"./app"}, HealthPath: "/health", Replicas: 3}
	if err := n.reconcileReleaseFleet(t.Context(), desired); err != nil {
		t.Fatal(err)
	}
	if len(n.active) != 3 || len(n.targets) != 3 {
		t.Fatalf("active=%d targets=%d", len(n.active), len(n.targets))
	}
	seen := map[string]bool{}
	for range 3 {
		target, done := n.acquireTarget()
		done()
		seen[target] = true
	}
	if len(seen) != 3 {
		t.Fatalf("ready replicas were not all placed in rotation: %#v", seen)
	}
}

func TestReconcileReleaseFleetLaunchesReplicasConcurrently(t *testing.T) {
	n := &node{inflight: make(map[string]int)}
	allStarted := make(chan struct{})
	releaseStarts := make(chan struct{})
	var started atomic.Int32
	var closeOnce sync.Once
	n.startReplica = func(_ context.Context, desired sdk.ReleaseManifest, port int) (*process, error) {
		if started.Add(1) == 3 {
			closeOnce.Do(func() { close(allStarted) })
		}
		<-releaseStarts
		return &process{cmd: &exec.Cmd{Process: &os.Process{Pid: 400 + port}}, version: desired.Version, identity: releaseApplyIdentity(desired, nil), port: port, done: make(chan struct{})}, nil
	}
	desired := sdk.ReleaseManifest{Version: "parallel", Command: []string{"./app"}, HealthPath: "/health", Replicas: 3}
	result := make(chan error, 1)
	go func() { result <- n.reconcileReleaseFleet(t.Context(), desired) }()
	select {
	case <-allStarted:
	case <-time.After(300 * time.Millisecond):
		close(releaseStarts)
		t.Fatalf("only %d of 3 replicas started before blocking", started.Load())
	}
	close(releaseStarts)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

func TestReconcileReleaseFleetRestartsWhenSameArtifactConfigurationChanges(t *testing.T) {
	n := &node{inflight: make(map[string]int), serviceBindings: map[string]string{"DATABASE_URL": "postgres://one"}}
	starts := 0
	n.startReplica = func(_ context.Context, desired sdk.ReleaseManifest, port int) (*process, error) {
		starts++
		return &process{cmd: &exec.Cmd{}, version: desired.Version, identity: releaseApplyIdentity(desired, n.serviceBindings), port: port, done: make(chan struct{})}, nil
	}
	desired := sdk.ReleaseManifest{Version: "legacy-prefix", ArtifactSHA: strings.Repeat("a", 64), Command: []string{"./app"}, Environment: map[string]string{"MODE": "one"}, HealthPath: "/health", Replicas: 1}
	if err := n.reconcileReleaseFleet(t.Context(), desired); err != nil {
		t.Fatal(err)
	}
	for _, update := range []func(*sdk.ReleaseManifest){
		func(m *sdk.ReleaseManifest) { m.Command = []string{"./worker"} },
		func(m *sdk.ReleaseManifest) { m.Environment = map[string]string{"MODE": "two"} },
		func(m *sdk.ReleaseManifest) { m.HealthPath = "/ready" },
	} {
		update(&desired)
		if err := n.reconcileReleaseFleet(t.Context(), desired); err != nil {
			t.Fatal(err)
		}
	}
	n.serviceBindings["DATABASE_URL"] = "postgres://two"
	if err := n.reconcileReleaseFleet(t.Context(), desired); err != nil {
		t.Fatal(err)
	}
	if starts != 5 || n.active[0].identity != releaseApplyIdentity(desired, n.serviceBindings) {
		t.Fatalf("same-artifact updates did not replace process: starts=%d identity=%s", starts, n.active[0].identity)
	}
}

func TestFailedReleaseCacheTracksSameArtifactConfiguration(t *testing.T) {
	manifest := &sdk.NodeDesiredRelease{SchemaVersion: "v1", System: "api", Version: "legacy-prefix", ArtifactSHA: strings.Repeat("b", 64), Command: []string{"./app"}, Environment: map[string]string{"MODE": "one"}, HealthPath: "/health", Replicas: 1}
	control := &fakeNodeControl{snapshot: sdk.NodeSnapshot{SchemaVersion: "v1", System: "api", Desired: manifest}}
	n := &node{control: control, system: "api", publicPort: 8080, inflight: make(map[string]int), drivers: driver.NewRegistry()}
	starts := 0
	n.startReplica = func(context.Context, sdk.ReleaseManifest, int) (*process, error) {
		starts++
		return nil, fmt.Errorf("fixture startup failure")
	}
	if err := n.reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := n.reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	if starts != 1 {
		t.Fatalf("unchanged failed release retried unexpectedly: starts=%d", starts)
	}
	manifest.Environment = map[string]string{"MODE": "two"}
	if err := n.reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	if starts != 2 {
		t.Fatalf("updated configuration was suppressed by failure cache: starts=%d", starts)
	}
}

func TestReleaseCacheDirectoryUsesFullArtifactDigest(t *testing.T) {
	root := t.TempDir()
	first := sdk.ReleaseManifest{Version: "a1b2c3d4e5f6", ArtifactSHA: "a1b2c3d4e5f6" + strings.Repeat("0", 52)}
	second := sdk.ReleaseManifest{Version: "a1b2c3d4e5f6", ArtifactSHA: "a1b2c3d4e5f6" + strings.Repeat("1", 52)}
	if releaseCacheDir(root, first) == releaseCacheDir(root, second) {
		t.Fatal("distinct full digests with the same legacy version share a cache directory")
	}
}

func TestReconcileReleaseFleetRejectsMissingExecutable(t *testing.T) {
	control := &fakeNodeControl{snapshot: sdk.NodeSnapshot{
		SchemaVersion: "v1",
		System:        "api",
		Desired:       &sdk.NodeDesiredRelease{SchemaVersion: "v1", System: "api", Version: "bad", HealthPath: "/health", Replicas: 1},
	}}
	n := &node{control: control, system: "api", publicPort: 8080, hostname: "node-one", inflight: make(map[string]int), drivers: driver.NewRegistry()}
	if err := n.reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	if control.observed.Phase != "release-failed" || !strings.Contains(control.observed.Message, "no executable command") {
		t.Fatalf("malformed desired release was not reported cleanly: %#v", control.observed)
	}
}

func TestStopTerminatesReplicaProcessGroup(t *testing.T) {
	if _, err := os.Stat("/proc/self/stat"); err != nil {
		t.Skip("process state inspection requires Linux /proc")
	}
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	cmd := exec.Command("/bin/sh", "-c", "sleep 30 & echo $! > "+pidFile+"; wait")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p := &process{cmd: cmd, done: make(chan struct{})}
	n := &node{}
	go func() { p.setExit(cmd.Wait()) }()
	var childPID int
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(pidFile); err == nil {
			childPID, _ = strconv.Atoi(strings.TrimSpace(string(data)))
			if childPID > 0 {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if childPID <= 0 {
		n.stop(p)
		t.Fatal("child process did not start")
	}
	t.Cleanup(func() { n.stop(p) })
	n.stop(p)
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", childPID))
		if os.IsNotExist(err) || (err == nil && len(strings.Fields(string(stat))) > 2 && strings.Fields(string(stat))[2] == "Z") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("replica child %d is still running after stop", childPID)
}

func TestReapExitedReplicaCleansUpItsWorkers(t *testing.T) {
	if _, err := os.Stat("/proc/self/stat"); err != nil {
		t.Skip("process state inspection requires Linux /proc")
	}
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	cmd := exec.Command("/bin/sh", "-c", "sleep 30 & echo $! > "+pidFile+"; exit 0")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p := &process{cmd: cmd, version: "crashed", port: 18080, done: make(chan struct{})}
	go func() { p.setExit(cmd.Wait()) }()
	var childPID int
	exited := false
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(pidFile); err == nil {
			childPID, _ = strconv.Atoi(strings.TrimSpace(string(data)))
		}
		select {
		case <-p.done:
			exited = true
		default:
		}
		if childPID > 0 && exited {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if childPID <= 0 || !exited {
		t.Fatalf("child or exited process was not observed: child=%d exited=%t", childPID, exited)
	}
	n := &node{active: []*process{p}, inflight: make(map[string]int)}
	if n.reapExited() != 1 || len(n.active) != 0 {
		t.Fatal("exited replica was not removed")
	}
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", childPID))
		if os.IsNotExist(err) || (err == nil && len(strings.Fields(string(stat))) > 2 && strings.Fields(string(stat))[2] == "Z") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("worker %d outlived its exited replica", childPID)
}

func TestHealthCheckDoesNotFollowRedirects(t *testing.T) {
	var redirected atomic.Int32
	external := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { redirected.Add(1) }))
	defer external.Close()
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Redirect(w, &http.Request{}, external.URL, http.StatusFound)
	}))
	defer local.Close()
	port, err := strconv.Atoi(strings.TrimPrefix(local.URL, "http://127.0.0.1:"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	err = waitHealthy(ctx, port, "/health", &process{done: make(chan struct{})})
	if err == nil {
		t.Fatal("redirected endpoint was accepted as healthy")
	}
	if redirected.Load() != 0 {
		t.Fatalf("health check followed redirect to another host %d times", redirected.Load())
	}
}

func TestExpiredCapacityLeaseRestoresReplicasWithoutAgent(t *testing.T) {
	control := &fakeNodeControl{snapshot: sdk.NodeSnapshot{SchemaVersion: "v1", System: "api", Desired: &sdk.NodeDesiredRelease{SchemaVersion: "v1", System: "api", Version: "release-one", Command: []string{"./app"}, HealthPath: "/health", Replicas: 3, CapacityLease: &sdk.CapacityLease{ExpiresAt: time.Now().Add(-time.Minute), RestoreReplicas: 1}}}}
	n := &node{control: control, system: "api", publicPort: 8080, hostname: "node-one", inflight: make(map[string]int), drivers: driver.NewRegistry()}
	n.startReplica = func(_ context.Context, desired sdk.ReleaseManifest, port int) (*process, error) {
		return &process{cmd: &exec.Cmd{Process: &os.Process{Pid: 301}}, version: desired.Version, port: port, done: make(chan struct{})}, nil
	}
	if err := n.reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(n.active) != 1 || control.observed.DesiredReplicas != 1 || control.observed.ReadyReplicas != 1 || control.observed.CapacityLease == nil || control.observed.CapacityLease.Phase != "expired-restored" {
		t.Fatalf("expired lease was not restored: active=%d observed=%#v", len(n.active), control.observed)
	}
}

func TestRealReplicaFleetServesTrafficAndScalesDown(t *testing.T) {
	if _, err := os.Stat("/usr/bin/python3"); err != nil {
		t.Skip("python3 runtime is unavailable")
	}
	application := `#!/usr/bin/python3
import http.server
import os

class Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path != "/health":
            self.send_response(404)
            self.end_headers()
            return
        body = str(os.getpid()).encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
    def log_message(self, format, *args):
        pass

http.server.HTTPServer(("127.0.0.1", int(os.environ["PORT"])), Handler).serve_forever()
`
	artifact := archive(t, "app", 0o750, application)
	digest := sha256.Sum256(artifact)
	control := &fakeNodeControl{artifact: artifact}
	n := &node{control: control, system: "real-replicas", publicPort: 8080, inflight: make(map[string]int), releaseRoot: t.TempDir()}
	desired := sdk.ReleaseManifest{SchemaVersion: "v1", System: "real-replicas", Version: hex.EncodeToString(digest[:])[:12], ArtifactSHA: hex.EncodeToString(digest[:]), Command: []string{"./app"}, HealthPath: "/health", PublicPort: 8080, Replicas: 3}
	if err := n.reconcileReleaseFleet(t.Context(), desired); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, replica := range n.active {
			n.stop(replica)
		}
	})
	seen := map[string]bool{}
	for range 12 {
		request := httptest.NewRequest(http.MethodGet, "http://canter.test/health", nil)
		response := httptest.NewRecorder()
		n.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
		}
		seen[strings.TrimSpace(response.Body.String())] = true
	}
	if len(seen) != 3 {
		t.Fatalf("traffic did not reach all three real processes: %#v", seen)
	}
	desired.Replicas = 1
	if err := n.reconcileReleaseFleet(t.Context(), desired); err != nil {
		t.Fatal(err)
	}
	if len(n.active) != 1 || len(n.targets) != 1 {
		t.Fatalf("scale-down left active=%d targets=%d", len(n.active), len(n.targets))
	}
}

func TestRealReplicaScaleFailureKeepsOriginalServing(t *testing.T) {
	if _, err := os.Stat("/usr/bin/python3"); err != nil {
		t.Skip("python3 runtime is unavailable")
	}
	application := `#!/usr/bin/python3
import http.server
import os
import sys

port = int(os.environ["PORT"])
if port == 18082:
    sys.exit(12)

class Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.end_headers()
        self.wfile.write(str(os.getpid()).encode())
    def log_message(self, format, *args):
        pass

http.server.HTTPServer(("127.0.0.1", port), Handler).serve_forever()
`
	artifact := archive(t, "app", 0o750, application)
	digest := sha256.Sum256(artifact)
	n := &node{control: &fakeNodeControl{artifact: artifact}, system: "failure-replicas", publicPort: 8080, inflight: make(map[string]int), releaseRoot: t.TempDir()}
	desired := sdk.ReleaseManifest{SchemaVersion: "v1", System: "failure-replicas", Version: hex.EncodeToString(digest[:])[:12], ArtifactSHA: hex.EncodeToString(digest[:]), Command: []string{"./app"}, HealthPath: "/health", PublicPort: 8080, Replicas: 1}
	if err := n.reconcileReleaseFleet(t.Context(), desired); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, replica := range n.active {
			n.stop(replica)
		}
	})
	desired.Replicas = 3
	if err := n.reconcileReleaseFleet(t.Context(), desired); err == nil {
		t.Fatal("unhealthy third replica was accepted")
	}
	if len(n.active) != 1 || len(n.targets) != 1 {
		t.Fatalf("failed scale changed serving fleet: active=%d targets=%d", len(n.active), len(n.targets))
	}
	response := httptest.NewRecorder()
	n.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://canter.test/health", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("original replica stopped serving after failed scale: %d %s", response.Code, response.Body.String())
	}
}

func TestRealCapacityLeaseExpiresAndRestoresWithoutAgent(t *testing.T) {
	if _, err := os.Stat("/usr/bin/python3"); err != nil {
		t.Skip("python3 runtime is unavailable")
	}
	application := `#!/usr/bin/python3
import http.server
import os

class Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.end_headers()
    def log_message(self, format, *args):
        pass

http.server.HTTPServer(("127.0.0.1", int(os.environ["PORT"])), Handler).serve_forever()
`
	artifact := archive(t, "app", 0o750, application)
	digest := sha256.Sum256(artifact)
	expires := time.Now().Add(4 * time.Second)
	control := &fakeNodeControl{artifact: artifact, snapshot: sdk.NodeSnapshot{SchemaVersion: "v1", System: "leased-replicas", Desired: &sdk.NodeDesiredRelease{SchemaVersion: "v1", System: "leased-replicas", Version: hex.EncodeToString(digest[:])[:12], ArtifactSHA: hex.EncodeToString(digest[:]), Command: []string{"./app"}, HealthPath: "/health", PublicPort: 8080, Replicas: 3, CapacityLease: &sdk.CapacityLease{ExpiresAt: expires, RestoreReplicas: 1}}}}
	n := &node{control: control, system: "leased-replicas", publicPort: 8080, hostname: "node-one", inflight: make(map[string]int), drivers: driver.NewRegistry(), releaseRoot: t.TempDir()}
	t.Cleanup(func() {
		for _, replica := range n.active {
			n.stop(replica)
		}
	})
	if err := n.reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(n.active) != 3 || control.observed.CapacityLease == nil || control.observed.CapacityLease.Phase != "active" {
		t.Fatalf("lease did not begin at three replicas: active=%d observed=%#v", len(n.active), control.observed)
	}
	time.Sleep(time.Until(expires) + 100*time.Millisecond)
	if err := n.reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(n.active) != 1 || control.observed.DesiredReplicas != 1 || control.observed.ReadyReplicas != 1 || control.observed.CapacityLease == nil || control.observed.CapacityLease.Phase != "expired-restored" {
		t.Fatalf("lease expiry did not restore one real replica: active=%d observed=%#v", len(n.active), control.observed)
	}
}

func TestExtractTarGzPreservesExecutable(t *testing.T) {
	dir := t.TempDir()
	if err := extractTarGz(archive(t, "app", 0o750, "binary"), dir); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "app"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o750 {
		t.Fatalf("mode=%o", info.Mode().Perm())
	}
}

func TestExtractTarGzRejectsTraversal(t *testing.T) {
	if err := extractTarGz(archive(t, "../escape", 0o600, "bad"), t.TempDir()); err == nil {
		t.Fatal("path traversal archive was accepted")
	}
}

func TestExtractTarGzChecksGzipTrailerAndRejectsTrailingMembers(t *testing.T) {
	valid := archive(t, "app", 0o750, "binary")
	badChecksum := append([]byte(nil), valid...)
	badChecksum[len(badChecksum)-8] ^= 0xff
	secondMember := append(append([]byte(nil), valid...), valid...)
	trailing := append(append([]byte(nil), valid...), 0x00)
	compressedReader, err := gzip.NewReader(bytes.NewReader(valid))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := io.ReadAll(compressedReader)
	if err != nil {
		t.Fatal(err)
	}
	if err := compressedReader.Close(); err != nil {
		t.Fatal(err)
	}
	plain = append(plain, 0x41)
	var tailed bytes.Buffer
	tailedWriter := gzip.NewWriter(&tailed)
	if _, err := tailedWriter.Write(plain); err != nil {
		t.Fatal(err)
	}
	if err := tailedWriter.Close(); err != nil {
		t.Fatal(err)
	}
	for name, artifact := range map[string][]byte{"checksum": badChecksum, "second gzip member": secondMember, "trailing byte": trailing, "nonzero tar tail": tailed.Bytes()} {
		t.Run(name, func(t *testing.T) {
			if err := extractTarGz(artifact, t.TempDir()); err == nil {
				t.Fatal("invalid gzip trailer or trailing data was accepted")
			}
		})
	}
}

func TestExtractTarGzRejectsDuplicatePathsAndCapsEntries(t *testing.T) {
	duplicate := archiveHeaders(t,
		tar.Header{Name: "app", Mode: 0o750, Typeflag: tar.TypeReg},
		tar.Header{Name: "app", Mode: 0o750, Typeflag: tar.TypeReg},
	)
	if err := extractTarGz(duplicate, t.TempDir()); err == nil {
		t.Fatal("duplicate archive paths were accepted")
	}

	headers := make([]tar.Header, maxNodeArtifactEntries+1)
	for i := range headers {
		headers[i] = tar.Header{Name: fmt.Sprintf("dir-%04d", i), Mode: 0o750, Typeflag: tar.TypeDir}
	}
	if err := extractTarGz(archiveHeaders(t, headers...), t.TempDir()); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Fatalf("entry limit was not enforced: %v", err)
	}
}

func TestReleaseCacheRetainsFiveVerifiedDirectoriesAndProtectsActive(t *testing.T) {
	root := t.TempDir()
	base := time.Now().Add(-time.Hour)
	paths := make([]string, 0, 7)
	for index := 0; index < 7; index++ {
		digest := fmt.Sprintf("%064x", index+1)
		dir := filepath.Join(root, digest[:12]+"-"+digest)
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := writeVerifiedReleaseMarker(dir, digest); err != nil {
			t.Fatal(err)
		}
		stamp := base.Add(time.Duration(index) * time.Second)
		if err := os.Chtimes(dir, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, dir)
	}
	n := &node{active: []*process{{releaseDir: paths[1]}}}
	n.pruneReleaseCache(root, "")
	for index, dir := range paths {
		_, err := os.Stat(dir)
		switch index {
		case 0:
			if !os.IsNotExist(err) {
				t.Fatalf("oldest unused release was retained: err=%v", err)
			}
		case 1:
			if err != nil {
				t.Fatalf("active release was pruned: %v", err)
			}
		default:
			if index >= 2 && err != nil {
				t.Fatalf("recent release %d was pruned: %v", index, err)
			}
		}
	}
}

func TestMaterializeRejectsUntrustedVersionBeforeFilesystemMutation(t *testing.T) {
	root := t.TempDir()
	victim := filepath.Join(filepath.Dir(root), filepath.Base(root)+"-victim")
	if err := os.Mkdir(victim, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(victim) })
	sentinel := filepath.Join(victim, "keep")
	if err := os.WriteFile(sentinel, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	artifact := archive(t, "app", 0o750, "binary")
	control := &fakeNodeControl{artifact: artifact}
	n := &node{control: control, releaseRoot: root}
	digest := sha256.Sum256(artifact)
	manifest := sdk.ReleaseManifest{Version: "../" + filepath.Base(victim), ArtifactSHA: hex.EncodeToString(digest[:])}
	if _, err := n.materialize(t.Context(), manifest); err == nil {
		t.Fatal("unsafe stored release version was accepted")
	}
	if control.artifactReads != 0 {
		t.Fatalf("artifact was fetched before validating release version: reads=%d", control.artifactReads)
	}
	if data, err := os.ReadFile(sentinel); err != nil || string(data) != "keep" {
		t.Fatalf("path outside release root was modified: data=%q err=%v", data, err)
	}
}

func TestNodeUsesTypedGatewayForControlAndObservedState(t *testing.T) {
	gateway := &fakeNodeControl{}
	n := &node{control: gateway, system: "api", publicPort: 8080, hostname: "node-one"}
	if err := n.applyControl(t.Context(), &sdk.RuntimeControl{ID: "ctl_one", Action: "restart"}); err != nil {
		t.Fatal(err)
	}
	if gateway.acked != "ctl_one" || !n.restartRequested {
		t.Fatalf("ack=%q restart=%v", gateway.acked, n.restartRequested)
	}
	if err := n.writeObserved(t.Context(), sdk.ObservedRelease{Phase: "waiting"}); err != nil {
		t.Fatal(err)
	}
	if gateway.observed.SchemaVersion != "v1" || gateway.observed.System != "api" || gateway.observed.Node != "node-one" {
		t.Fatalf("observed=%#v", gateway.observed)
	}
}

func TestReleaseProcessEnvironmentProtectsRuntimeOwnedValues(t *testing.T) {
	environment := releaseProcessEnvironment(
		[]string{"PATH=/usr/bin", "PORT=old", "DUPLICATE=first", "DUPLICATE=second"},
		map[string]string{
			"PORT":                        "8080",
			"CANTER_RELEASE_VERSION":      "spoofed",
			"CANTER_SERVICE_DATABASE_URL": "postgres://attacker",
			"APPLICATION_MODE":            "production",
		},
		map[string]string{"CANTER_SERVICE_DATABASE_URL": "postgres://managed"},
		18080,
		"release-actual",
	)
	got := make(map[string]string, len(environment))
	for _, entry := range environment {
		key, value, ok := strings.Cut(entry, "=")
		if !ok || key == "" {
			t.Fatalf("invalid environment entry %q", entry)
		}
		if _, duplicate := got[key]; duplicate {
			t.Fatalf("duplicate environment key %q", key)
		}
		got[key] = value
	}
	if got["PORT"] != "18080" || got["CANTER_RELEASE_VERSION"] != "release-actual" || got["CANTER_SERVICE_DATABASE_URL"] != "postgres://managed" {
		t.Fatalf("runtime-owned values were not protected: %#v", got)
	}
	if got["APPLICATION_MODE"] != "production" || got["PATH"] != "/usr/bin" || got["DUPLICATE"] != "second" {
		t.Fatalf("ordinary environment values were not preserved: %#v", got)
	}
}

func TestReleaseHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_RELEASE_HELPER") != "1" {
		return
	}
	port, err := strconv.Atoi(os.Getenv("PORT"))
	if err != nil || port < 1 {
		fmt.Fprintln(os.Stderr, "helper requires a valid PORT")
		os.Exit(2)
	}
	version := os.Getenv("APP_VERSION")
	if content, err := os.ReadFile("app"); err == nil {
		for line := range strings.Lines(string(content)) {
			if embedded, ok := strings.CutPrefix(line, "# release-version "); ok {
				version = strings.TrimSpace(embedded)
			}
		}
	}
	if content, err := os.ReadFile("version.txt"); err == nil && strings.TrimSpace(string(content)) != "" {
		version = strings.TrimSpace(string(content))
	}
	unhealthy := os.Getenv("UNHEALTHY") == "1"
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		if marker := os.Getenv("HEALTH_MARK_FILE"); marker != "" {
			if file, err := os.OpenFile(marker, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
				_, _ = file.WriteString("x")
				_ = file.Close()
			}
		}
		if unhealthy {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(version))
	})
	if unhealthy {
		go func() {
			time.Sleep(150 * time.Millisecond)
			os.Exit(12)
		}()
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := http.Serve(listener, mux); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(3)
	}
	os.Exit(0)
}

type releaseArchiveFile struct {
	name    string
	mode    int64
	content string
}

func archiveFiles(t *testing.T, files ...releaseArchiveFile) []byte {
	t.Helper()
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	tw := tar.NewWriter(gz)
	for _, file := range files {
		if err := tw.WriteHeader(&tar.Header{Name: file.name, Mode: file.mode, Size: int64(len(file.content)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(file.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func releaseHelperScript(t *testing.T) string {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	executable, err = filepath.Abs(executable)
	if err != nil {
		t.Fatal(err)
	}
	return "#!/bin/sh\nGO_WANT_RELEASE_HELPER=1 exec " + shellQuote(executable) + " '-test.run=^TestReleaseHelperProcess$'\n"
}

func releaseHelperArtifact(t *testing.T, version string) []byte {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	executable, err = filepath.Abs(executable)
	if err != nil {
		t.Fatal(err)
	}
	script := releaseHelperScript(t)
	return archiveFiles(t,
		releaseArchiveFile{name: "app", mode: 0o750, content: script},
		releaseArchiveFile{name: "version.txt", mode: 0o640, content: version + "\n"},
	)
}

type releaseArtifactControl struct {
	mu           sync.Mutex
	artifacts    map[string][]byte
	reads        map[string]int
	casManifests map[string][]byte
	casBlobs     map[string][]byte
	blobReads    map[string]int
}

func (f *releaseArtifactControl) Snapshot(context.Context) (sdk.NodeSnapshot, error) {
	return sdk.NodeSnapshot{SchemaVersion: "v1", System: "fast-reconcile"}, nil
}
func (f *releaseArtifactControl) Artifact(_ context.Context, digest string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	artifact, ok := f.artifacts[digest]
	if !ok {
		return nil, fmt.Errorf("unknown artifact %s", digest)
	}
	f.reads[digest]++
	return append([]byte(nil), artifact...), nil
}
func (f *releaseArtifactControl) Manifest(_ context.Context, digest string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	manifest, ok := f.casManifests[digest]
	if !ok {
		return nil, fmt.Errorf("unknown manifest %s", digest)
	}
	return append([]byte(nil), manifest...), nil
}
func (f *releaseArtifactControl) Blob(_ context.Context, digest string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	blob, ok := f.casBlobs[digest]
	if !ok {
		return nil, fmt.Errorf("unknown blob %s", digest)
	}
	if f.blobReads == nil {
		f.blobReads = make(map[string]int)
	}
	f.blobReads[digest]++
	return append([]byte(nil), blob...), nil
}
func (f *releaseArtifactControl) resetBlobReads() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.blobReads = make(map[string]int)
}
func (f *releaseArtifactControl) totalBlobReads() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	total := 0
	for _, count := range f.blobReads {
		total += count
	}
	return total
}
func (f *releaseArtifactControl) PutObserved(context.Context, sdk.ObservedRelease) error { return nil }
func (f *releaseArtifactControl) AckControl(context.Context, string) error               { return nil }
func (f *releaseArtifactControl) PutRuntimeActionResult(context.Context, string, sdk.RuntimeActionResult) error {
	return nil
}
func (f *releaseArtifactControl) artifactReads(digest string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads[digest]
}

func fastReconcileManifest(artifact []byte, version string, unhealthy bool, healthMarker string) sdk.ReleaseManifest {
	digest := sha256.Sum256(artifact)
	sha := hex.EncodeToString(digest[:])
	environment := map[string]string{"APP_VERSION": version}
	if unhealthy {
		environment["UNHEALTHY"] = "1"
		environment["HEALTH_MARK_FILE"] = healthMarker
	}
	return sdk.ReleaseManifest{SchemaVersion: "v1", System: "fast-reconcile", Version: sha[:12], ArtifactSHA: sha, Command: []string{"./app"}, Environment: environment, HealthPath: "/healthz", Replicas: 2}
}

func TestFastReconcileZeroDowntimeAndRollback(t *testing.T) {
	artifacts := make(map[string][]byte)
	manifests := make(map[string]sdk.ReleaseManifest)
	healthMarker := filepath.Join(t.TempDir(), "v3-health-probes")
	for _, version := range []string{"v1", "v2", "v3"} {
		artifact := releaseHelperArtifact(t, version)
		manifest := fastReconcileManifest(artifact, version, version == "v3", healthMarker)
		artifacts[manifest.ArtifactSHA] = artifact
		manifests[version] = manifest
	}
	control := &releaseArtifactControl{artifacts: artifacts, reads: make(map[string]int)}
	n := &node{control: control, system: "fast-reconcile", publicPort: 8080, inflight: make(map[string]int), releaseRoot: t.TempDir()}
	t.Cleanup(func() {
		for _, replica := range n.active {
			n.stop(replica)
		}
	})
	ctx := context.Background()
	if err := n.reconcileReleaseFleet(ctx, manifests["v1"]); err != nil {
		t.Fatalf("initial v1 release: %v", err)
	}
	proxyServer := httptest.NewServer(n)
	defer proxyServer.Close()

	var attempts, non200, transportErrors, invalidBodies atomic.Int64
	stopLoad := make(chan struct{})
	var loadWG sync.WaitGroup
	client := &http.Client{Transport: &http.Transport{MaxIdleConns: 64, MaxIdleConnsPerHost: 32, IdleConnTimeout: 10 * time.Second}, Timeout: 2 * time.Second}
	for worker := 0; worker < 4; worker++ {
		loadWG.Add(1)
		go func(worker int) {
			defer loadWG.Done()
			time.Sleep(time.Duration(worker) * 5 * time.Millisecond)
			ticker := time.NewTicker(20 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stopLoad:
					return
				case <-ticker.C:
				}
				attempts.Add(1)
				response, err := client.Get(proxyServer.URL + "/")
				if err != nil {
					transportErrors.Add(1)
					continue
				}
				body, err := io.ReadAll(response.Body)
				_ = response.Body.Close()
				if err != nil {
					transportErrors.Add(1)
					continue
				}
				if response.StatusCode != http.StatusOK {
					non200.Add(1)
					continue
				}
				if value := string(body); value != "v1" && value != "v2" {
					invalidBodies.Add(1)
				}
			}
		}(worker)
	}
	var stopOnce sync.Once
	stopGenerator := func() {
		stopOnce.Do(func() {
			close(stopLoad)
			loadWG.Wait()
		})
	}
	defer stopGenerator()

	time.Sleep(250 * time.Millisecond)
	warmStart := time.Now()
	warmErr := n.reconcileReleaseFleet(ctx, manifests["v2"])
	warmLatency := time.Since(warmStart)
	if warmErr != nil {
		stopGenerator()
		t.Fatalf("warm v1 -> v2 release: %v", warmErr)
	}
	proxyVersion := func(want string) {
		response, err := client.Get(proxyServer.URL + "/")
		if err != nil {
			t.Fatalf("version probe: %v", err)
		}
		body, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if err != nil || response.StatusCode != http.StatusOK || string(body) != want {
			t.Fatalf("version probe status=%d body=%q err=%v, want %s", response.StatusCode, body, err, want)
		}
	}
	proxyVersion("v2")

	unhealthyStart := time.Now()
	unhealthyErr := n.reconcileReleaseFleet(ctx, manifests["v3"])
	unhealthyLatency := time.Since(unhealthyStart)
	if unhealthyErr == nil {
		stopGenerator()
		t.Fatal("unhealthy v3 release was accepted")
	}
	if marker, err := os.ReadFile(healthMarker); err != nil || len(marker) == 0 {
		stopGenerator()
		t.Fatalf("v3 health endpoint was not probed: bytes=%d err=%v", len(marker), err)
	}
	if len(n.active) != manifests["v2"].Replicas {
		stopGenerator()
		t.Fatalf("unhealthy release changed active fleet: active=%d", len(n.active))
	}
	proxyVersion("v2")

	rollbackStart := time.Now()
	rollbackErr := n.reconcileReleaseFleet(ctx, manifests["v1"])
	rollbackLatency := time.Since(rollbackStart)
	if rollbackErr != nil {
		stopGenerator()
		t.Fatalf("rollback v2 -> v1 release: %v", rollbackErr)
	}
	proxyVersion("v1")
	time.Sleep(250 * time.Millisecond)
	stopGenerator()

	v1Reads := control.artifactReads(manifests["v1"].ArtifactSHA)
	t.Logf("fast reconcile load test: attempts=%d non_200=%d transport_errors=%d invalid_bodies=%d warm_deploy=%v unhealthy_reject=%v rollback=%v v1_artifact_reads=%d", attempts.Load(), non200.Load(), transportErrors.Load(), invalidBodies.Load(), warmLatency, unhealthyLatency, rollbackLatency, v1Reads)
	if non200.Load() != 0 || transportErrors.Load() != 0 || invalidBodies.Load() != 0 {
		t.Fatalf("load test observed non_200=%d transport_errors=%d invalid_bodies=%d", non200.Load(), transportErrors.Load(), invalidBodies.Load())
	}
	if attempts.Load() < 75 {
		t.Fatalf("load generator produced only %d attempts", attempts.Load())
	}
	if v1Reads != 1 {
		t.Fatalf("rollback refetched v1 artifact: reads=%d", v1Reads)
	}
	if warmLatency >= 2*time.Second {
		t.Fatalf("warm deploy exceeded 2s gate: %v", warmLatency)
	}
	if rollbackLatency >= 600*time.Millisecond {
		t.Fatalf("rollback exceeded 600ms gate: %v", rollbackLatency)
	}
}

func writeCASFixtureFile(t *testing.T, root, name string, content []byte, mode os.FileMode) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func casReleaseFixtureDir(t *testing.T, version string) string {
	t.Helper()
	root := t.TempDir()
	app := releaseHelperScript(t) + "# release-version " + version + "\n"
	writeCASFixtureFile(t, root, "app", []byte(app), 0o750)
	for index := 0; index < 10; index++ {
		content := make([]byte, 1<<20)
		for offset := range content {
			content[offset] = byte((offset + index*31) % 251)
		}
		writeCASFixtureFile(t, root, fmt.Sprintf("assets/asset-%02d.bin", index), content, 0o640)
	}
	return root
}

func stageCASReleaseFixture(t *testing.T, control *releaseArtifactControl, root string) sdk.ReleaseManifest {
	t.Helper()
	artifactManifest, canonical, digest, byDigest, err := sdk.BuildArtifactManifest(root)
	if err != nil {
		t.Fatal(err)
	}
	control.mu.Lock()
	if control.casManifests == nil {
		control.casManifests = make(map[string][]byte)
	}
	if control.casBlobs == nil {
		control.casBlobs = make(map[string][]byte)
	}
	control.casManifests[digest] = append([]byte(nil), canonical...)
	control.mu.Unlock()
	if len(artifactManifest.Files) != 11 {
		t.Fatalf("CAS fixture has %d files, want 11", len(artifactManifest.Files))
	}
	for blobDigest, localPath := range byDigest {
		content, err := os.ReadFile(localPath)
		if err != nil {
			t.Fatal(err)
		}
		control.mu.Lock()
		control.casBlobs[blobDigest] = content
		control.mu.Unlock()
	}
	return sdk.ReleaseManifest{SchemaVersion: "v1", System: "fast-reconcile", Version: digest[:12], ArtifactSHA: digest, ArtifactFormat: sdk.ArtifactFormatCASFilesV1, Command: []string{"./app"}, Environment: map[string]string{"APP_VERSION": "fixture"}, HealthPath: "/healthz", Replicas: 1}
}

func activeCASStats(n *node) (blobsReused, blobsFetched int, bytesFetched int64) {
	for _, replica := range n.active {
		blobsReused += replica.blobsReused
		blobsFetched += replica.blobsFetched
		bytesFetched += replica.bytesFetched
	}
	return blobsReused, blobsFetched, bytesFetched
}

func TestFastReconcileCASDeltaSync(t *testing.T) {
	control := &releaseArtifactControl{artifacts: make(map[string][]byte), reads: make(map[string]int), casManifests: make(map[string][]byte), casBlobs: make(map[string][]byte), blobReads: make(map[string]int)}
	v1Manifest := stageCASReleaseFixture(t, control, casReleaseFixtureDir(t, "v1"))
	v2Manifest := stageCASReleaseFixture(t, control, casReleaseFixtureDir(t, "v2"))
	releaseRoot := t.TempDir()
	n := &node{control: control, system: "fast-reconcile", publicPort: 8080, inflight: make(map[string]int), releaseRoot: releaseRoot}
	t.Cleanup(func() {
		for _, replica := range n.active {
			n.stop(replica)
		}
	})
	ctx := context.Background()
	if err := n.reconcileReleaseFleet(ctx, v1Manifest); err != nil {
		t.Fatalf("initial CAS v1 release: %v", err)
	}
	proxyServer := httptest.NewServer(n)
	defer proxyServer.Close()
	client := &http.Client{Transport: &http.Transport{MaxIdleConns: 64, MaxIdleConnsPerHost: 32, IdleConnTimeout: 10 * time.Second}, Timeout: 2 * time.Second}

	var attempts, non200, transportErrors, invalidBodies atomic.Int64
	stopLoad := make(chan struct{})
	var loadWG sync.WaitGroup
	for worker := 0; worker < 4; worker++ {
		loadWG.Add(1)
		go func(worker int) {
			defer loadWG.Done()
			time.Sleep(time.Duration(worker) * 4 * time.Millisecond)
			ticker := time.NewTicker(15 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stopLoad:
					return
				case <-ticker.C:
				}
				attempts.Add(1)
				response, err := client.Get(proxyServer.URL + "/")
				if err != nil {
					transportErrors.Add(1)
					continue
				}
				body, err := io.ReadAll(response.Body)
				_ = response.Body.Close()
				if err != nil {
					transportErrors.Add(1)
					continue
				}
				if response.StatusCode != http.StatusOK {
					non200.Add(1)
					continue
				}
				if value := string(body); value != "v1" && value != "v2" {
					invalidBodies.Add(1)
				}
			}
		}(worker)
	}
	var stopOnce sync.Once
	stopGenerator := func() {
		stopOnce.Do(func() {
			close(stopLoad)
			loadWG.Wait()
		})
	}
	defer stopGenerator()
	time.Sleep(250 * time.Millisecond)

	control.resetBlobReads()
	warmStart := time.Now()
	warmErr := n.reconcileReleaseFleet(ctx, v2Manifest)
	warmLatency := time.Since(warmStart)
	if warmErr != nil {
		stopGenerator()
		t.Fatalf("warm CAS v1 -> v2 release: %v", warmErr)
	}
	response, err := client.Get(proxyServer.URL + "/")
	if err != nil {
		stopGenerator()
		t.Fatalf("post-cutover probe: %v", err)
	}
	body, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil || response.StatusCode != http.StatusOK || string(body) != "v2" {
		stopGenerator()
		t.Fatalf("post-cutover probe status=%d body=%q err=%v", response.StatusCode, body, err)
	}
	time.Sleep(200 * time.Millisecond)
	stopGenerator()

	blobsReused, blobsFetched, bytesFetched := activeCASStats(n)
	t.Logf("CAS delta sync: attempts=%d non_200=%d transport_errors=%d invalid_bodies=%d blobs_reused=%d blobs_fetched=%d bytes_fetched=%d warm_deploy=%v blob_reads=%d", attempts.Load(), non200.Load(), transportErrors.Load(), invalidBodies.Load(), blobsReused, blobsFetched, bytesFetched, warmLatency, control.totalBlobReads())
	if non200.Load() != 0 || transportErrors.Load() != 0 || invalidBodies.Load() != 0 {
		t.Fatalf("load test observed non_200=%d transport_errors=%d invalid_bodies=%d", non200.Load(), transportErrors.Load(), invalidBodies.Load())
	}
	if attempts.Load() < 40 {
		t.Fatalf("load generator produced only %d attempts", attempts.Load())
	}
	if blobsFetched != 1 {
		t.Fatalf("v2 fetched %d blobs, want exactly 1", blobsFetched)
	}
	if blobsReused != 10 {
		t.Fatalf("v2 reused %d blobs, want 10 unchanged asset blobs", blobsReused)
	}
	if bytesFetched < 1 || bytesFetched > 4096 {
		t.Fatalf("v2 fetched %d bytes, want only the small changed executable blob", bytesFetched)
	}
	if control.totalBlobReads() != 1 {
		t.Fatalf("control plane served %d blobs during v2 deploy, want 1", control.totalBlobReads())
	}
	if warmLatency >= 2*time.Second {
		t.Fatalf("CAS warm deploy exceeded 2s gate: %v", warmLatency)
	}
	for index := 0; index < 10; index++ {
		name := filepath.Join("assets", fmt.Sprintf("asset-%02d.bin", index))
		v1Info, err := os.Stat(filepath.Join(releaseCacheDir(releaseRoot, v1Manifest), name))
		if err != nil {
			t.Fatal(err)
		}
		v2Info, err := os.Stat(filepath.Join(releaseCacheDir(releaseRoot, v2Manifest), name))
		if err != nil {
			t.Fatal(err)
		}
		if !os.SameFile(v1Info, v2Info) {
			t.Fatalf("asset %s is not hardlink-shared between v1 and v2", name)
		}
		if v2Info.Mode().Perm() != 0o640 {
			t.Fatalf("asset %s mode = %o, want 640", name, v2Info.Mode().Perm())
		}
	}
}

func TestMaterializeCASVerifiedCacheSkipsControlPlaneReads(t *testing.T) {
	source := t.TempDir()
	writeCASFixtureFile(t, source, "app", []byte("#!/bin/sh\n"), 0o750)
	artifactManifest, canonical, digest, byDigest, err := sdk.BuildArtifactManifest(source)
	if err != nil {
		t.Fatal(err)
	}
	if len(artifactManifest.Files) != 1 {
		t.Fatal("fixture did not build")
	}
	control := &releaseArtifactControl{casManifests: map[string][]byte{digest: canonical}, casBlobs: make(map[string][]byte)}
	for blobDigest, localPath := range byDigest {
		content, err := os.ReadFile(localPath)
		if err != nil {
			t.Fatal(err)
		}
		control.casBlobs[blobDigest] = content
	}
	releaseRoot := t.TempDir()
	n := &node{control: control, system: "fast-reconcile", releaseRoot: releaseRoot}
	manifest := sdk.ReleaseManifest{SchemaVersion: "v1", System: "fast-reconcile", Version: digest[:12], ArtifactSHA: digest, ArtifactFormat: sdk.ArtifactFormatCASFilesV1, Command: []string{"./app"}, HealthPath: "/healthz", Replicas: 1}
	firstDir, firstStats, err := n.materializeWithStats(context.Background(), manifest)
	if err != nil {
		t.Fatal(err)
	}
	if firstStats.cacheHit || firstStats.blobsFetched != 1 {
		t.Fatalf("first materialize stats=%+v", firstStats)
	}
	control.casManifests = nil
	control.casBlobs = nil
	secondDir, secondStats, err := n.materializeWithStats(context.Background(), manifest)
	if err != nil {
		t.Fatalf("verified cache did not satisfy second materialize: %v", err)
	}
	if secondDir != firstDir || !secondStats.cacheHit || secondStats.blobsFetched != 0 || secondStats.bytesFetched != 0 {
		t.Fatalf("second dir=%q stats=%+v, want cache hit without fetches", secondDir, secondStats)
	}
}
