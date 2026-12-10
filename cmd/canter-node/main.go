package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/canter0/canter/internal/nodeclient"
	"github.com/canter0/canter/internal/runtime/driver"
	"github.com/canter0/canter/sdk"

	"golang.org/x/sync/errgroup"
)

type process struct {
	cmd                *exec.Cmd
	version            string
	identity           string
	port               int
	releaseDir         string
	artifactDuration   time.Duration
	bootHealthDuration time.Duration
	cacheHit           bool
	blobsReused        int
	blobsFetched       int
	bytesFetched       int64
	done               chan struct{}
	mu                 sync.Mutex
	exitErr            error
}

type nodeControl interface {
	Snapshot(context.Context) (sdk.NodeSnapshot, error)
	Artifact(context.Context, string) ([]byte, error)
	PutObserved(context.Context, sdk.ObservedRelease) error
	AckControl(context.Context, string) error
	PutRuntimeActionResult(context.Context, string, sdk.RuntimeActionResult) error
}

type nodeCASControl interface {
	Manifest(context.Context, string) ([]byte, error)
	Blob(context.Context, string) ([]byte, error)
}

const (
	maxNodeArtifactBytes         = 512 << 20
	maxNodeArtifactEntries       = 4096
	maxNodeArtifactPathBytes     = 512
	maxNodeArtifactMetadataBytes = 16 << 10
	maxReplicaLogBytes           = 10 << 20
)

// replicaLogWriter bounds the shared per-release log file even when several
// replicas write to it at once. It accepts discarded bytes so applications
// cannot block or crash when the diagnostic budget is exhausted.
type replicaLogWriter struct {
	mu   *sync.Mutex
	file *os.File
}

func (w replicaLogWriter) Write(p []byte) (int, error) {
	originalLength := len(p)
	w.mu.Lock()
	defer w.mu.Unlock()
	info, err := w.file.Stat()
	if err != nil {
		return 0, err
	}
	remaining := maxReplicaLogBytes - info.Size()
	if remaining <= 0 {
		return originalLength, nil
	}
	if int64(len(p)) > remaining {
		p = p[:remaining]
	}
	if _, err := w.file.Write(p); err != nil {
		return 0, err
	}
	return originalLength, nil
}

type zeroOnlyWriter struct{}

func (zeroOnlyWriter) Write(p []byte) (int, error) {
	for _, b := range p {
		if b != 0 {
			return 0, fmt.Errorf("nonzero data after tar end marker")
		}
	}
	return len(p), nil
}

func (p *process) setExit(err error) { p.mu.Lock(); p.exitErr = err; p.mu.Unlock(); close(p.done) }
func (p *process) err() error        { p.mu.Lock(); defer p.mu.Unlock(); return p.exitErr }

type node struct {
	control                 nodeControl
	system                  string
	publicPort              int
	routingMu               sync.Mutex
	inflight                map[string]int
	targets                 []string
	proxies                 map[string]*httputil.ReverseProxy
	proxyTransport          *http.Transport
	nextTarget              uint64
	active                  []*process
	failedIdentity          string
	restarts                int
	lastControl             string
	hostname                string
	lastObservedFingerprint string
	lastObservedAt          time.Time
	drivers                 *driver.Registry
	serviceBindings         map[string]string
	services                []sdk.ObservedService
	runtimePlan             sdk.RuntimePlan
	nextServiceCheck        time.Time
	restartRequested        bool
	startReplica            func(context.Context, sdk.ReleaseManifest, int) (*process, error)
	releaseRoot             string
	logMu                   sync.Mutex
	materializeMu           sync.Mutex
}

func main() {
	system := flag.String("system", "", "system name")
	gatewayURL := flag.String("gateway", "", "HTTPS node capability gateway URL")
	tokenFile := flag.String("token-file", "/etc/canter/node.token", "node credential file")
	publicPort := flag.Int("public-port", 8080, "public proxy port")
	flag.Parse()
	if *system == "" || *gatewayURL == "" || *tokenFile == "" || *publicPort < 1 || *publicPort > 65535 {
		log.Fatal("system, gateway, token-file, and a valid public-port are required")
	}
	control, err := nodeclient.New(*gatewayURL, *tokenFile)
	if err != nil {
		log.Fatal(err)
	}
	hostname, _ := os.Hostname()
	drivers := driver.NewRegistry()
	drivers.Register("database", "postgres", driver.Postgres{})
	drivers.Register("database", "postgresql", driver.Postgres{})
	n := &node{control: control, system: *system, publicPort: *publicPort, hostname: hostname, drivers: drivers, inflight: make(map[string]int)}
	go func() {
		addr := fmt.Sprintf(":%d", n.publicPort)
		server := &http.Server{Addr: addr, Handler: n, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
		if err := server.ListenAndServe(); err != nil {
			log.Fatalf("proxy: %v", err)
		}
	}()
	if err := n.run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func (n *node) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	target, release := n.acquireTarget()
	if target == "" {
		http.Error(w, "canter release is not ready", http.StatusServiceUnavailable)
		return
	}
	defer release()
	proxy, err := n.proxyFor(target)
	if err != nil {
		http.Error(w, "canter release unavailable", http.StatusBadGateway)
		return
	}
	proxy.ServeHTTP(w, r)
}

type nodeWatcher interface {
	Watch(context.Context, string) (sdk.NodeSnapshot, string, bool, error)
}

var errNodeWatchUnsupported = errors.New("node watch is unsupported by the gateway")

func (n *node) run(ctx context.Context) error {
	if watcher, ok := n.control.(nodeWatcher); ok {
		err := n.runWatch(ctx, watcher)
		if !errors.Is(err, errNodeWatchUnsupported) {
			return err
		}
		log.Printf("node watch unsupported; falling back to one-second polling")
	}
	return n.runPoll(ctx)
}

func (n *node) runPoll(ctx context.Context) error {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if err := n.reconcile(ctx); err != nil {
			log.Printf("reconcile: %v", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (n *node) runWatch(ctx context.Context, watcher nodeWatcher) error {
	since := ""
	backoff := 100 * time.Millisecond
	for {
		snapshot, etag, changed, err := watcher.Watch(ctx, since)
		if err != nil {
			if errors.Is(err, ctx.Err()) {
				return ctx.Err()
			}
			var status interface{ StatusCode() int }
			if errors.As(err, &status) && (status.StatusCode() == http.StatusNotFound || status.StatusCode() == http.StatusNotImplemented) {
				return errNodeWatchUnsupported
			}
			log.Printf("node watch: %v", err)
			timer := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
			if backoff < time.Second {
				backoff *= 2
				if backoff > time.Second {
					backoff = time.Second
				}
			}
			continue
		}
		backoff = 100 * time.Millisecond
		if etag != "" {
			since = etag
		}
		if changed {
			err = n.reconcileSnapshot(ctx, snapshot)
		} else {
			err = n.reconcile(ctx)
		}
		if err != nil {
			log.Printf("reconcile: %v", err)
		}
	}
}

func (n *node) reconcile(ctx context.Context) error {
	snapshot, err := n.control.Snapshot(ctx)
	if err != nil {
		return err
	}
	return n.reconcileSnapshot(ctx, snapshot)
}

func (n *node) reconcileSnapshot(ctx context.Context, snapshot sdk.NodeSnapshot) error {
	if snapshot.SchemaVersion != "v1" || snapshot.System != n.system {
		return fmt.Errorf("gateway snapshot does not belong to node system")
	}
	if n.reapExited() > 0 {
		n.failedIdentity = ""
		_ = n.writeObserved(ctx, sdk.ObservedRelease{Phase: "recovering", Restarts: n.restarts, ReadyReplicas: len(n.active), Message: "one or more application replicas exited"})
	}
	if err := n.applyControl(ctx, snapshot.Control); err != nil {
		return err
	}
	if err := n.reconcileServices(ctx, snapshot.RuntimePlan); err != nil {
		_ = n.writeObserved(ctx, sdk.ObservedRelease{Phase: "provisioning-services", Restarts: n.restarts, Message: err.Error()})
		return err
	}
	if err := n.reconcileRuntimeAction(ctx, snapshot.RuntimeAction); err != nil {
		log.Printf("runtime action: %v", err)
	}
	if snapshot.Desired == nil {
		return n.writeObserved(ctx, sdk.ObservedRelease{Phase: "waiting", Restarts: n.restarts, Message: "no desired release"})
	}
	d := snapshot.Desired
	desired := sdk.ReleaseManifest{SchemaVersion: d.SchemaVersion, System: d.System, Version: d.Version, ArtifactSHA: d.ArtifactSHA, ArtifactFormat: d.ArtifactFormat, Command: d.Command, Environment: d.Environment, HealthPath: d.HealthPath, PublicPort: d.PublicPort, Replicas: d.Replicas, CapacityLease: d.CapacityLease, RequestedAt: d.RequestedAt}
	if desired.System != n.system || desired.SchemaVersion != "v1" {
		return fmt.Errorf("desired release does not belong to node system")
	}
	if desired.Replicas < 1 {
		desired.Replicas = 1
	}
	if lease := desired.CapacityLease; lease != nil {
		if lease.ExpiresAt.IsZero() || lease.RestoreReplicas < 1 {
			return fmt.Errorf("desired release contains an invalid capacity lease")
		}
		if !time.Now().UTC().Before(lease.ExpiresAt) {
			desired.Replicas = lease.RestoreReplicas
		}
	}
	if n.failedIdentity == releaseApplyIdentity(desired, n.serviceBindings) && !n.restartRequested {
		return nil
	}
	if err := n.reconcileReleaseFleet(ctx, desired); err != nil {
		if len(n.active) == 0 {
			n.failedIdentity = releaseApplyIdentity(desired, n.serviceBindings)
		}
		return n.writeObserved(ctx, n.observed(desired, "release-failed", len(n.active) > 0, err.Error()))
	}
	return n.writeObserved(ctx, n.observed(desired, "running", len(n.active) == desired.Replicas, ""))
}

func (n *node) reconcileReleaseFleet(ctx context.Context, desired sdk.ReleaseManifest) error {
	if len(desired.Command) == 0 || strings.TrimSpace(desired.Command[0]) == "" {
		return fmt.Errorf("desired release has no executable command")
	}
	if !strings.HasPrefix(desired.HealthPath, "/") || len(desired.HealthPath) > 2048 {
		return fmt.Errorf("desired release has an invalid health path")
	}
	identity := releaseApplyIdentity(desired, n.serviceBindings)
	identityMatches := len(n.active) > 0
	for _, current := range n.active {
		identityMatches = identityMatches && current.identity == identity
	}
	if n.restartRequested || !identityMatches {
		transitionStart := time.Now()
		old := append([]*process(nil), n.active...)
		candidates, err := n.launchReplicaGroup(ctx, desired, desired.Replicas)
		if err != nil {
			n.restartRequested = false
			return err
		}
		cutoverStart := time.Now()
		n.active = candidates
		n.setTargets(processTargets(candidates))
		for _, previous := range old {
			target := processTarget(previous)
			n.waitForDrain(ctx, target, 10*time.Second)
			n.stop(previous)
			n.removeProxy(target)
		}
		cutoverDuration := time.Since(cutoverStart)
		if n.restartRequested {
			n.restarts++
		}
		n.restartRequested = false
		n.failedIdentity = ""
		n.logReleaseTimings(desired, candidates, cutoverDuration, time.Since(transitionStart))
		return nil
	}
	if len(n.active) < desired.Replicas {
		transitionStart := time.Now()
		added, err := n.launchReplicaGroup(ctx, desired, desired.Replicas-len(n.active))
		if err != nil {
			return err
		}
		cutoverStart := time.Now()
		n.active = append(n.active, added...)
		n.setTargets(processTargets(n.active))
		n.logReleaseTimings(desired, added, time.Since(cutoverStart), time.Since(transitionStart))
	}
	if len(n.active) > desired.Replicas {
		cutoverStart := time.Now()
		removed := append([]*process(nil), n.active[desired.Replicas:]...)
		n.active = append([]*process(nil), n.active[:desired.Replicas]...)
		n.setTargets(processTargets(n.active))
		for _, previous := range removed {
			target := processTarget(previous)
			n.waitForDrain(ctx, target, 10*time.Second)
			n.stop(previous)
			n.removeProxy(target)
		}
		log.Printf("release transition system=%s version=%s artifact_ms=0 boot_health_ms=0 cutover_ms=%d total_ms=%d cache_hit=true blobs_reused=0 blobs_fetched=0 bytes_fetched=0", n.system, desired.Version, time.Since(cutoverStart).Milliseconds(), time.Since(cutoverStart).Milliseconds())
	}
	return nil
}

func (n *node) launchReplicaGroup(ctx context.Context, desired sdk.ReleaseManifest, count int) ([]*process, error) {
	if count < 1 {
		return nil, nil
	}
	candidates := make([]*process, count)
	errs := make([]error, count)
	ports := make([]int, 0, count)
	reserved := make([]*process, 0, count)
	for len(ports) < count {
		port := n.nextProcessPort(reserved)
		ports = append(ports, port)
		reserved = append(reserved, &process{port: port})
	}
	launchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var cancelOnce sync.Once
	var wg sync.WaitGroup
	for index, port := range ports {
		wg.Add(1)
		go func(index, port int) {
			defer wg.Done()
			candidate, err := n.launchReplica(launchCtx, desired, port)
			if err != nil {
				errs[index] = err
				cancelOnce.Do(cancel)
				return
			}
			candidates[index] = candidate
		}(index, port)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			for _, started := range candidates {
				n.stop(started)
			}
			return nil, err
		}
	}
	return candidates, nil
}

func (n *node) logReleaseTimings(desired sdk.ReleaseManifest, candidates []*process, cutover, total time.Duration) {
	var artifact, boot time.Duration
	var bytesFetched int64
	blobsReused, blobsFetched := 0, 0
	cacheHit := len(candidates) > 0
	for _, candidate := range candidates {
		if candidate.artifactDuration > artifact {
			artifact = candidate.artifactDuration
		}
		if candidate.bootHealthDuration > boot {
			boot = candidate.bootHealthDuration
		}
		cacheHit = cacheHit && candidate.cacheHit
		blobsReused += candidate.blobsReused
		blobsFetched += candidate.blobsFetched
		bytesFetched += candidate.bytesFetched
	}
	log.Printf("release transition system=%s version=%s artifact_ms=%d boot_health_ms=%d cutover_ms=%d total_ms=%d cache_hit=%t blobs_reused=%d blobs_fetched=%d bytes_fetched=%d", n.system, desired.Version, artifact.Milliseconds(), boot.Milliseconds(), cutover.Milliseconds(), total.Milliseconds(), cacheHit, blobsReused, blobsFetched, bytesFetched)
}

func (n *node) reapExited() int {
	survivors := make([]*process, 0, len(n.active))
	exited := 0
	for _, current := range n.active {
		select {
		case <-current.done:
			log.Printf("release %s replica on port %d exited: %v", current.version, current.port, current.err())
			n.stop(current)
			n.removeProxy(processTarget(current))
			n.restarts++
			exited++
		default:
			survivors = append(survivors, current)
		}
	}
	if exited > 0 {
		n.active = survivors
		n.setTargets(processTargets(survivors))
	}
	return exited
}

func (n *node) nextProcessPort(extra []*process) int {
	used := make(map[int]struct{}, len(n.active)+len(extra))
	for _, current := range n.active {
		used[current.port] = struct{}{}
	}
	for _, current := range extra {
		used[current.port] = struct{}{}
	}
	for port := 18080; port <= 65535; port++ {
		if _, exists := used[port]; !exists {
			return port
		}
	}
	return 0
}

func (n *node) startRelease(ctx context.Context, desired sdk.ReleaseManifest, port int) (*process, error) {
	artifactStart := time.Now()
	dir, materialized, err := n.materializeWithStats(ctx, desired)
	artifactDuration := time.Since(artifactStart)
	if err != nil {
		return nil, err
	}
	if port < 1 {
		return nil, fmt.Errorf("no private application port is available")
	}
	command := desired.Command[0]
	if strings.HasPrefix(command, "./") {
		command = filepath.Join(dir, strings.TrimPrefix(command, "./"))
	}
	cmd := exec.Command(command, desired.Command[1:]...)
	cmd.Dir = dir
	cmd.Env = releaseProcessEnvironment(os.Environ(), desired.Environment, n.serviceBindings, port, desired.Version)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	logFile, err := os.OpenFile(filepath.Join(dir, "application.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return nil, err
	}
	boundedLog := replicaLogWriter{mu: &n.logMu, file: logFile}
	cmd.Stdout, cmd.Stderr = boundedLog, boundedLog
	if err := cmd.Start(); err != nil {
		logFile.Close()
		return nil, err
	}
	p := &process{cmd: cmd, version: desired.Version, identity: releaseApplyIdentity(desired, n.serviceBindings), port: port, releaseDir: dir, artifactDuration: artifactDuration, cacheHit: materialized.cacheHit, blobsReused: materialized.blobsReused, blobsFetched: materialized.blobsFetched, bytesFetched: materialized.bytesFetched, done: make(chan struct{})}
	go func() { err := cmd.Wait(); _ = logFile.Close(); p.setExit(err) }()
	healthStart := time.Now()
	if err := waitHealthy(ctx, port, desired.HealthPath, p); err != nil {
		n.stop(p)
		return nil, err
	}
	p.bootHealthDuration = time.Since(healthStart)
	return p, nil
}

// releaseApplyIdentity describes inputs that require a new application
// process. Version remains the legacy artifact-prefix identifier exposed to
// users and to CANTER_RELEASE_VERSION; this digest also captures configuration
// changes made against the same artifact.
func releaseApplyIdentity(manifest sdk.ReleaseManifest, serviceBindings map[string]string) string {
	identity, _ := json.Marshal(struct {
		ArtifactSHA     string            `json:"artifactSha256"`
		ArtifactFormat  string            `json:"artifactFormat,omitempty"`
		Command         []string          `json:"command"`
		Environment     map[string]string `json:"environment,omitempty"`
		ServiceBindings map[string]string `json:"serviceBindings,omitempty"`
		HealthPath      string            `json:"healthPath"`
	}{manifest.ArtifactSHA, manifest.ArtifactFormat, manifest.Command, manifest.Environment, serviceBindings, manifest.HealthPath})
	sum := sha256.Sum256(identity)
	return hex.EncodeToString(sum[:])
}

func (n *node) launchReplica(ctx context.Context, desired sdk.ReleaseManifest, port int) (*process, error) {
	if n.startReplica != nil {
		return n.startReplica(ctx, desired, port)
	}
	return n.startRelease(ctx, desired, port)
}

// releaseProcessEnvironment makes the runtime boundary explicit. Release
// authors may set ordinary application variables, but they cannot redirect the
// candidate away from the node's private port, spoof its observed version, or
// replace a managed-service binding. Producing one value per key also avoids
// depending on platform-specific duplicate-environment behavior.
func releaseProcessEnvironment(base []string, desired, serviceBindings map[string]string, port int, version string) []string {
	values := make(map[string]string, len(base)+len(desired)+len(serviceBindings)+2)
	for _, entry := range base {
		key, value, ok := strings.Cut(entry, "=")
		if ok && key != "" {
			values[key] = value
		}
	}
	for key, value := range desired {
		values[key] = value
	}
	for key, value := range serviceBindings {
		values[key] = value
	}
	values["PORT"] = strconv.Itoa(port)
	values["CANTER_RELEASE_VERSION"] = version
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	environment := make([]string, 0, len(keys))
	for _, key := range keys {
		environment = append(environment, key+"="+values[key])
	}
	return environment
}

func waitHealthy(ctx context.Context, port int, path string, process *process) error {
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	client := &http.Client{Timeout: time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	probe := func() bool {
		resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d%s", port, path))
		if err != nil {
			return false
		}
		_ = resp.Body.Close()
		return resp.StatusCode >= 200 && resp.StatusCode < 300
	}
	backoff := 10 * time.Millisecond
	for {
		if probe() {
			return nil
		}
		select {
		case <-process.done:
			return fmt.Errorf("candidate exited before health: %v", process.err())
		case <-deadline.C:
			return fmt.Errorf("candidate did not become healthy within 30s")
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		backoff *= 2
		if backoff > 100*time.Millisecond {
			backoff = 100 * time.Millisecond
		}
	}
}

const retainedVerifiedReleaseDirectories = 5

type materializeStats struct {
	cacheHit     bool
	blobsReused  int
	blobsFetched int
	bytesFetched int64
}

func (n *node) materialize(ctx context.Context, manifest sdk.ReleaseManifest) (string, error) {
	dir, _, err := n.materializeWithStats(ctx, manifest)
	return dir, err
}

func (n *node) materializeWithStats(ctx context.Context, manifest sdk.ReleaseManifest) (string, materializeStats, error) {
	stats := materializeStats{}
	if len(manifest.ArtifactSHA) != sha256.Size*2 || manifest.ArtifactSHA != strings.ToLower(manifest.ArtifactSHA) {
		return "", stats, fmt.Errorf("desired release has an invalid artifact digest")
	}
	digest, err := hex.DecodeString(manifest.ArtifactSHA)
	if err != nil || len(digest) != sha256.Size || manifest.Version != manifest.ArtifactSHA[:12] {
		return "", stats, fmt.Errorf("desired release version does not match its artifact digest")
	}
	format := manifest.ArtifactFormat
	if format == "" {
		format = "tar.gz"
	}
	if format != "tar.gz" && format != sdk.ArtifactFormatCASFilesV1 {
		return "", stats, fmt.Errorf("desired release has unsupported artifact format %q", manifest.ArtifactFormat)
	}
	root := n.releaseRoot
	if root == "" {
		root = "/var/lib/canter-node/releases"
	}
	// Keep cached trees isolated by the full digest. The public release version
	// remains a 12-character prefix for compatibility with existing manifests.
	dir := releaseCacheDir(root, manifest)
	n.materializeMu.Lock()
	defer n.materializeMu.Unlock()
	if verifiedReleaseDir(dir, manifest.ArtifactSHA) {
		now := time.Now()
		_ = os.Chtimes(dir, now, now)
		n.pruneReleaseCache(root, dir)
		stats.cacheHit = true
		return dir, stats, nil
	}
	if err := os.MkdirAll(root, 0o750); err != nil {
		return "", stats, err
	}
	temp, err := os.MkdirTemp(root, ".incoming-")
	if err != nil {
		return "", stats, err
	}
	cleanupTemp := true
	defer func() {
		if cleanupTemp {
			_ = os.RemoveAll(temp)
		}
	}()
	if format == sdk.ArtifactFormatCASFilesV1 {
		control, ok := n.control.(nodeCASControl)
		if !ok {
			return "", stats, fmt.Errorf("node control does not support content-addressed artifacts")
		}
		stats, err = materializeCASRelease(ctx, control, root, temp, manifest.ArtifactSHA)
		if err != nil {
			return "", stats, err
		}
	} else {
		artifact, err := n.control.Artifact(ctx, manifest.ArtifactSHA)
		if err != nil {
			return "", stats, err
		}
		sum := sha256.Sum256(artifact)
		if actual := hex.EncodeToString(sum[:]); actual != manifest.ArtifactSHA {
			return "", stats, fmt.Errorf("artifact digest mismatch: got %s", actual)
		}
		if err := extractTarGz(artifact, temp); err != nil {
			return "", stats, err
		}
	}
	if err := writeFileAtomically(filepath.Join(temp, ".artifact-sha256"), []byte(manifest.ArtifactSHA+"\n"), 0o640); err != nil {
		return "", stats, err
	}
	if err := writeVerifiedReleaseMarker(temp, manifest.ArtifactSHA); err != nil {
		return "", stats, err
	}
	if _, err := os.Lstat(dir); err == nil && n.releaseDirInUse(dir) {
		return "", stats, fmt.Errorf("active release cache for %s is not verified", manifest.ArtifactSHA)
	}
	_ = os.RemoveAll(dir)
	if err := os.Rename(temp, dir); err != nil {
		return "", stats, err
	}
	cleanupTemp = false
	n.pruneReleaseCache(root, dir)
	return dir, stats, nil
}

func materializeCASRelease(ctx context.Context, control nodeCASControl, root, temp, manifestDigest string) (materializeStats, error) {
	stats := materializeStats{}
	manifestBytes, err := control.Manifest(ctx, manifestDigest)
	if err != nil {
		return stats, err
	}
	sum := sha256.Sum256(manifestBytes)
	if actual := hex.EncodeToString(sum[:]); actual != manifestDigest {
		return stats, fmt.Errorf("artifact manifest digest mismatch: got %s", actual)
	}
	var manifest sdk.ArtifactManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return stats, fmt.Errorf("invalid artifact manifest JSON: %w", err)
	}
	if err := manifest.Validate(); err != nil {
		return stats, err
	}
	fetchStats, err := ensureCASBlobs(ctx, control, root, manifest)
	stats.blobsReused += fetchStats.blobsReused
	stats.blobsFetched += fetchStats.blobsFetched
	stats.bytesFetched += fetchStats.bytesFetched
	if err != nil {
		return stats, err
	}
	for _, file := range manifest.Files {
		target := filepath.Join(temp, filepath.FromSlash(file.Path))
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			return stats, err
		}
		blobPath := casBlobPath(root, file.SHA256, file.Mode)
		if file.Path == "application.log" {
			// The node appends this diagnostic log after materialization. Never
			// mutate an inode shared with the immutable CAS.
			if err := copyFileWithMode(blobPath, target, os.FileMode(file.Mode)); err != nil {
				return stats, fmt.Errorf("copy mutable artifact log %q: %w", file.Path, err)
			}
			continue
		}
		if err := os.Link(blobPath, target); err != nil {
			if !errors.Is(err, syscall.EXDEV) {
				return stats, fmt.Errorf("hardlink artifact file %q: %w", file.Path, err)
			}
			if err := copyFileWithMode(blobPath, target, os.FileMode(file.Mode)); err != nil {
				return stats, fmt.Errorf("copy artifact file %q across filesystems: %w", file.Path, err)
			}
		}
	}
	return stats, nil
}

type casBlobNeed struct {
	digest string
	mode   uint32
	size   int64
}

func ensureCASBlobs(ctx context.Context, control nodeCASControl, root string, manifest sdk.ArtifactManifest) (materializeStats, error) {
	stats := materializeStats{}
	needs := make(map[string]casBlobNeed)
	for _, file := range manifest.Files {
		key := file.SHA256 + ":" + strconv.FormatUint(uint64(file.Mode), 8)
		if existing, ok := needs[key]; ok {
			if existing.size != file.Size {
				return stats, fmt.Errorf("artifact blob %s has inconsistent sizes", file.SHA256)
			}
			continue
		}
		needs[key] = casBlobNeed{digest: file.SHA256, mode: file.Mode, size: file.Size}
	}
	ordered := make([]casBlobNeed, 0, len(needs))
	for _, need := range needs {
		ordered = append(ordered, need)
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].digest == ordered[j].digest {
			return ordered[i].mode < ordered[j].mode
		}
		return ordered[i].digest < ordered[j].digest
	})
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(8)
	var mu sync.Mutex
	for _, need := range ordered {
		need := need
		group.Go(func() error {
			fetched, bytesFetched, err := ensureCASBlob(groupCtx, control, root, need)
			if err != nil {
				return err
			}
			mu.Lock()
			if fetched {
				stats.blobsFetched++
				stats.bytesFetched += bytesFetched
			} else {
				stats.blobsReused++
			}
			mu.Unlock()
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return stats, err
	}
	return stats, nil
}

func casBlobPath(root, digest string, mode uint32) string {
	return filepath.Join(root, "cas", "sha256", fmt.Sprintf("%s-%04o", digest, mode))
}

func ensureCASBlob(ctx context.Context, control nodeCASControl, root string, need casBlobNeed) (bool, int64, error) {
	blobPath := casBlobPath(root, need.digest, need.mode)
	if info, err := os.Stat(blobPath); err == nil {
		if !info.Mode().IsRegular() || info.Size() != need.size || uint32(info.Mode().Perm()) != need.mode {
			return false, 0, fmt.Errorf("local CAS blob %s is corrupt", need.digest)
		}
		return false, 0, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, 0, err
	}
	blob, err := control.Blob(ctx, need.digest)
	if err != nil {
		return false, 0, err
	}
	if int64(len(blob)) != need.size {
		return false, 0, fmt.Errorf("blob %s size mismatch: expected %d, got %d", need.digest, need.size, len(blob))
	}
	sum := sha256.Sum256(blob)
	if actual := hex.EncodeToString(sum[:]); actual != need.digest {
		return false, 0, fmt.Errorf("blob digest mismatch: expected %s, got %s", need.digest, actual)
	}
	dir := filepath.Dir(blobPath)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return false, 0, err
	}
	temp, err := os.CreateTemp(dir, ".incoming-blob-")
	if err != nil {
		return false, 0, err
	}
	tempName := temp.Name()
	keepTemp := false
	defer func() {
		if !keepTemp {
			_ = os.Remove(tempName)
		}
	}()
	if _, err := temp.Write(blob); err != nil {
		_ = temp.Close()
		return false, 0, err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return false, 0, err
	}
	if err := temp.Close(); err != nil {
		return false, 0, err
	}
	if err := os.Chmod(tempName, os.FileMode(need.mode).Perm()); err != nil {
		return false, 0, err
	}
	if err := os.Rename(tempName, blobPath); err != nil {
		return false, 0, err
	}
	keepTemp = true
	return true, int64(len(blob)), nil
}

func copyFileWithMode(source, target string, mode os.FileMode) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	syncErr := out.Sync()
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(target)
		return copyErr
	}
	if syncErr != nil {
		_ = os.Remove(target)
		return syncErr
	}
	if closeErr != nil {
		_ = os.Remove(target)
		return closeErr
	}
	if err := os.Chmod(target, mode.Perm()); err != nil {
		_ = os.Remove(target)
		return err
	}
	return nil
}

func (n *node) releaseDirInUse(dir string) bool {
	for _, current := range n.active {
		if current.releaseDir == dir {
			return true
		}
	}
	return false
}

func verifiedReleaseDir(dir, digest string) bool {
	b, err := os.ReadFile(filepath.Join(dir, ".canter-verified"))
	return err == nil && strings.TrimSpace(string(b)) == digest
}

func writeFileAtomically(target string, content []byte, mode os.FileMode) error {
	temp, err := os.CreateTemp(filepath.Dir(target), "."+filepath.Base(target)+"-")
	if err != nil {
		return err
	}
	name := temp.Name()
	if _, err := temp.Write(content); err == nil {
		err = temp.Sync()
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Chmod(name, mode.Perm()); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, target); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

func writeVerifiedReleaseMarker(dir, digest string) error {
	marker, err := os.CreateTemp(dir, ".canter-verified-")
	if err != nil {
		return err
	}
	name := marker.Name()
	if _, err := marker.WriteString(digest + "\n"); err == nil {
		err = marker.Sync()
	}
	if closeErr := marker.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(name)
		return err
	}
	return os.Rename(name, filepath.Join(dir, ".canter-verified"))
}

func (n *node) pruneReleaseCache(root, keepDir string) {
	protected := map[string]struct{}{keepDir: {}}
	for _, current := range n.active {
		if current.releaseDir != "" {
			protected[current.releaseDir] = struct{}{}
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	type verifiedEntry struct {
		path    string
		modTime time.Time
	}
	verified := make([]verifiedEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.Name() == "cas" {
			continue
		}
		path := filepath.Join(root, entry.Name())
		if strings.HasPrefix(entry.Name(), ".incoming-") {
			if _, ok := protected[path]; !ok {
				_ = os.RemoveAll(path)
			}
			continue
		}
		if !entry.IsDir() {
			continue
		}
		marker, err := os.ReadFile(filepath.Join(path, ".canter-verified"))
		markerDigest := strings.TrimSpace(string(marker))
		decoded, decodeErr := hex.DecodeString(markerDigest)
		if err != nil || decodeErr != nil || len(decoded) != sha256.Size || markerDigest != strings.ToLower(markerDigest) {
			if _, ok := protected[path]; !ok {
				_ = os.RemoveAll(path)
			}
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		verified = append(verified, verifiedEntry{path: path, modTime: info.ModTime()})
	}
	sort.Slice(verified, func(i, j int) bool { return verified[i].modTime.After(verified[j].modTime) })
	for index, entry := range verified {
		if index < retainedVerifiedReleaseDirectories {
			continue
		}
		if _, ok := protected[entry.path]; ok {
			continue
		}
		_ = os.RemoveAll(entry.path)
	}
}

func releaseCacheDir(root string, manifest sdk.ReleaseManifest) string {
	return filepath.Join(root, manifest.Version+"-"+manifest.ArtifactSHA)
}

func extractTarGz(artifact []byte, destination string) error {
	compressed := bytes.NewReader(artifact)
	gz, err := gzip.NewReader(compressed)
	if err != nil {
		return err
	}
	defer gz.Close()
	gz.Multistream(false)
	expanded := &io.LimitedReader{R: gz, N: maxNodeArtifactBytes + 1}
	tr := tar.NewReader(expanded)
	seen := make(map[string]byte)
	entries := 0
	var expandedPayload int64
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			// tar.Reader stops at the archive terminator without reading through
			// gzip's checksum trailer. Drain the member before accepting it.
			if _, err := io.Copy(zeroOnlyWriter{}, expanded); err != nil {
				return fmt.Errorf("finish tar.gz artifact: %w", err)
			}
			if expanded.N == 0 {
				return fmt.Errorf("artifact expanded stream exceeds %d bytes", maxNodeArtifactBytes)
			}
			if compressed.Len() != 0 {
				return fmt.Errorf("artifact contains trailing compressed data")
			}
			return nil
		}
		if err != nil {
			return err
		}
		entries++
		if entries > maxNodeArtifactEntries {
			return fmt.Errorf("artifact contains more than %d entries", maxNodeArtifactEntries)
		}
		if len(header.Name) == 0 || len(header.Name) > maxNodeArtifactPathBytes || strings.Contains(header.Name, "\\") {
			return fmt.Errorf("unsafe artifact path %q", header.Name)
		}
		clean := path.Clean(header.Name)
		canonicalName := header.Name
		if header.Typeflag == tar.TypeDir {
			canonicalName = strings.TrimSuffix(canonicalName, "/")
		}
		if clean != canonicalName || clean == "." || clean == ".." || path.IsAbs(header.Name) || strings.HasPrefix(clean, "../") {
			return fmt.Errorf("unsafe artifact path %q", header.Name)
		}
		if _, duplicate := seen[clean]; duplicate {
			return fmt.Errorf("artifact contains duplicate path %q", clean)
		}
		for ancestor := path.Dir(clean); ancestor != "." && ancestor != "/"; ancestor = path.Dir(ancestor) {
			if seen[ancestor] == tar.TypeReg {
				return fmt.Errorf("artifact path %q descends from regular file %q", clean, ancestor)
			}
		}
		if header.Typeflag == tar.TypeReg {
			for existing := range seen {
				if strings.HasPrefix(existing, clean+"/") {
					return fmt.Errorf("artifact regular file %q conflicts with child path %q", clean, existing)
				}
			}
		}
		metadataBytes := len(header.Uname) + len(header.Gname) + len(header.Linkname)
		if len(header.PAXRecords) > 32 || len(header.Xattrs) > 32 {
			return fmt.Errorf("artifact header %q contains excessive metadata", clean)
		}
		for key, value := range header.PAXRecords {
			metadataBytes += len(key) + len(value)
		}
		for key, value := range header.Xattrs {
			metadataBytes += len(key) + len(value)
		}
		if metadataBytes > maxNodeArtifactMetadataBytes || header.Mode < 0 || header.Mode&^int64(0o777) != 0 || header.Size < 0 {
			return fmt.Errorf("artifact header %q exceeds safe metadata limits", clean)
		}
		path := filepath.Join(destination, clean)
		switch header.Typeflag {
		case tar.TypeDir:
			if header.Size != 0 {
				return fmt.Errorf("artifact directory %q declares data", clean)
			}
			if err := os.MkdirAll(path, 0o750); err != nil {
				return err
			}
		case tar.TypeReg:
			expandedPayload += header.Size
			if expandedPayload > maxNodeArtifactBytes {
				return fmt.Errorf("artifact expands beyond %d bytes", maxNodeArtifactBytes)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
				return err
			}
			mode := os.FileMode(header.Mode) & 0o750
			f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
			if err != nil {
				return err
			}
			_, copyErr := io.CopyN(f, tr, header.Size)
			closeErr := f.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		default:
			return fmt.Errorf("unsupported artifact entry %q", header.Name)
		}
		seen[clean] = header.Typeflag
	}
}

func (n *node) stop(p *process) {
	if p == nil || p.cmd.Process == nil {
		return
	}
	// Release commands may start worker processes. Keep the entire replica in
	// its own process group so scaling, failed health checks, and shutdown reap
	// the workers along with the entrypoint.
	_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGTERM)
	select {
	case <-p.done:
		// The entrypoint can exit before its workers. Continue through the
		// process-group cleanup below so those workers do not outlive the replica.
	case <-time.After(5 * time.Second):
	}
	_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
	select {
	case <-p.done:
	case <-time.After(time.Second):
	}
}

func (n *node) applyControl(ctx context.Context, control *sdk.RuntimeControl) error {
	if control == nil || control.ID == "" || control.ID == n.lastControl {
		return nil
	}
	n.lastControl = control.ID
	if control.Action != "restart" {
		return fmt.Errorf("unsupported runtime control %q", control.Action)
	}
	n.restartRequested = true
	return n.control.AckControl(ctx, control.ID)
}

func (n *node) observed(desired sdk.ReleaseManifest, phase string, healthy bool, message string) sdk.ObservedRelease {
	o := sdk.ObservedRelease{Phase: phase, DesiredVersion: desired.Version, DesiredReplicas: desired.Replicas, ReadyReplicas: len(n.active), Restarts: n.restarts, PublicPort: n.publicPort, Healthy: healthy, Message: message, Services: n.services}
	if lease := desired.CapacityLease; lease != nil {
		leasePhase := "active"
		if !time.Now().UTC().Before(lease.ExpiresAt) {
			leasePhase = "expiry-pending-restore"
			if desired.Replicas == lease.RestoreReplicas && len(n.active) == lease.RestoreReplicas {
				leasePhase = "expired-restored"
			}
		}
		o.CapacityLease = &sdk.ObservedCapacityLease{ExpiresAt: lease.ExpiresAt, RestoreReplicas: lease.RestoreReplicas, Phase: leasePhase}
	}
	if len(n.active) > 0 {
		o.RunningVersion = n.active[0].version
		o.PID = n.active[0].cmd.Process.Pid
		o.InternalPort = n.active[0].port
		for _, current := range n.active {
			o.ReplicaPIDs = append(o.ReplicaPIDs, current.cmd.Process.Pid)
			if current.version != o.RunningVersion {
				o.RunningVersion = "mixed"
			}
		}
	}
	return o
}

func (n *node) writeObserved(ctx context.Context, observed sdk.ObservedRelease) error {
	if observed.PublicPort == 0 {
		observed.PublicPort = n.publicPort
	}
	if observed.Services == nil {
		observed.Services = n.services
	}
	fingerprint := fmt.Sprintf("%s|%s|%s|%d|%d|%d|%d|%d|%v|%v|%t|%s|%v", observed.Phase, observed.DesiredVersion, observed.RunningVersion, observed.PID, observed.Restarts, observed.InternalPort, observed.DesiredReplicas, observed.ReadyReplicas, observed.ReplicaPIDs, observed.CapacityLease, observed.Healthy, observed.Message, observed.Services)
	if fingerprint == n.lastObservedFingerprint && time.Since(n.lastObservedAt) < 30*time.Second {
		return nil
	}
	observed.SchemaVersion = "v1"
	observed.System = n.system
	observed.Node = n.hostname
	observed.UpdatedAt = time.Now().UTC()
	if err := n.control.PutObserved(ctx, observed); err != nil {
		return err
	}
	n.lastObservedFingerprint = fingerprint
	n.lastObservedAt = observed.UpdatedAt
	return nil
}

func (n *node) proxyFor(target string) (*httputil.ReverseProxy, error) {
	n.routingMu.Lock()
	defer n.routingMu.Unlock()
	if n.proxies == nil {
		n.proxies = make(map[string]*httputil.ReverseProxy)
	}
	if proxy, ok := n.proxies[target]; ok {
		return proxy, nil
	}
	u, err := url.Parse(target)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid release target %q", target)
	}
	if n.proxyTransport == nil {
		n.proxyTransport = &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			MaxIdleConns:          256,
			MaxIdleConnsPerHost:   64,
			MaxConnsPerHost:       128,
			IdleConnTimeout:       90 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			ExpectContinueTimeout: time.Second,
		}
	}
	proxy := httputil.NewSingleHostReverseProxy(u)
	proxy.Transport = n.proxyTransport
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, err error) {
		http.Error(w, "canter release unavailable", http.StatusBadGateway)
	}
	n.proxies[target] = proxy
	return proxy, nil
}

func (n *node) removeProxy(target string) {
	n.routingMu.Lock()
	delete(n.proxies, target)
	delete(n.inflight, target)
	n.routingMu.Unlock()
}

func (n *node) acquireTarget() (string, func()) {
	n.routingMu.Lock()
	if len(n.targets) == 0 {
		n.routingMu.Unlock()
		return "", func() {}
	}
	target := n.targets[n.nextTarget%uint64(len(n.targets))]
	n.nextTarget++
	n.inflight[target]++
	n.routingMu.Unlock()
	return target, func() {
		n.routingMu.Lock()
		n.inflight[target]--
		n.routingMu.Unlock()
	}
}

func (n *node) setTargets(targets []string) {
	n.routingMu.Lock()
	n.targets = append([]string(nil), targets...)
	if len(n.targets) == 0 {
		n.nextTarget = 0
	} else {
		n.nextTarget %= uint64(len(n.targets))
	}
	n.routingMu.Unlock()
}

func processTarget(process *process) string {
	return fmt.Sprintf("http://127.0.0.1:%d", process.port)
}

func processTargets(processes []*process) []string {
	targets := make([]string, 0, len(processes))
	for _, process := range processes {
		targets = append(targets, processTarget(process))
	}
	return targets
}

func (n *node) waitForDrain(ctx context.Context, target string, timeout time.Duration) {
	deadline := time.NewTimer(timeout)
	ticker := time.NewTicker(25 * time.Millisecond)
	defer deadline.Stop()
	defer ticker.Stop()
	for {
		n.routingMu.Lock()
		active := n.inflight[target]
		n.routingMu.Unlock()
		if active == 0 {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-deadline.C:
			return
		case <-ticker.C:
		}
	}
}

func (n *node) reconcileServices(ctx context.Context, plan *sdk.RuntimePlan) error {
	if time.Now().Before(n.nextServiceCheck) {
		return nil
	}
	if plan == nil {
		n.nextServiceCheck = time.Now().Add(10 * time.Second)
		return nil
	}
	if err := plan.Validate(n.system); err != nil {
		return err
	}
	bindings, services, err := n.drivers.Ensure(ctx, *plan)
	n.services = services
	if err != nil {
		n.nextServiceCheck = time.Now().Add(time.Second)
		return err
	}
	n.serviceBindings = bindings
	n.runtimePlan = *plan
	n.nextServiceCheck = time.Now().Add(10 * time.Second)
	return nil
}

func (n *node) reconcileRuntimeAction(ctx context.Context, envelope *sdk.NodeRuntimeAction) error {
	if envelope == nil {
		return nil
	}
	action, lease := envelope.Action, envelope.Lease
	if action.SchemaVersion != "v1" || action.System != n.system || action.ID == "" || action.Service == "" || action.Kind == "" {
		return fmt.Errorf("invalid runtime action")
	}
	if lease.FencingToken != action.FencingToken || !lease.ExpiresAt.After(time.Now().UTC()) || !strings.HasPrefix(action.ID, lease.ChangeID+"-") {
		return nil
	}
	actionCtx, cancel := context.WithDeadline(ctx, lease.ExpiresAt)
	defer cancel()
	result, executeErr := n.drivers.Execute(actionCtx, n.runtimePlan, action)
	if executeErr != nil {
		result = sdk.RuntimeActionResult{SchemaVersion: "v1", ID: action.ID, System: n.system, Service: action.Service, Kind: action.Kind, Phase: "failed", Message: executeErr.Error(), CompletedAt: time.Now().UTC()}
	}
	if err := n.control.PutRuntimeActionResult(ctx, action.ID, result); err != nil {
		return err
	}
	return executeErr
}
