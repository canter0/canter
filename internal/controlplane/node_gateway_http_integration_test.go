package controlplane

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/canter0/canter/sdk"
)

type fakeNodeGatewayEngine struct {
	observed   sdk.ObservedRelease
	mu         sync.Mutex
	generation string
}

func (f *fakeNodeGatewayEngine) NodeSnapshot(_ context.Context, system sdk.System) (sdk.NodeSnapshot, error) {
	f.mu.Lock()
	generation := f.generation
	f.mu.Unlock()
	if generation == "" {
		generation = "generation-one"
	}
	return sdk.NodeSnapshot{SchemaVersion: "v1", Generation: generation, System: system.Metadata.Name}, nil
}

func (f *fakeNodeGatewayEngine) setGeneration(generation string) {
	f.mu.Lock()
	f.generation = generation
	f.mu.Unlock()
}
func (f *fakeNodeGatewayEngine) NodeArtifact(context.Context, sdk.System, string, string) ([]byte, error) {
	return []byte("artifact"), nil
}
func (f *fakeNodeGatewayEngine) NodeManifest(context.Context, sdk.System, string) ([]byte, error) {
	return []byte(`{"schemaVersion":"v1","format":"cas-files-v1","files":[{"path":"app","mode":493,"size":0,"sha256":"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"}]}`), nil
}
func (f *fakeNodeGatewayEngine) NodeBlob(context.Context, sdk.System, string) ([]byte, error) {
	return []byte("blob"), nil
}
func (f *fakeNodeGatewayEngine) PutNodeObserved(_ context.Context, _ sdk.System, value sdk.ObservedRelease) error {
	f.observed = value
	return nil
}
func (f *fakeNodeGatewayEngine) PutNodeControlAck(context.Context, sdk.System, string, time.Time) error {
	return nil
}
func (f *fakeNodeGatewayEngine) PutNodeRuntimeActionResult(context.Context, sdk.System, sdk.RuntimeActionResult) error {
	return nil
}

func TestNodeGatewayTLSExchangeAndScopedRequests(t *testing.T) {
	store := integrationStore(t)
	ctx := context.Background()
	_, workspace, _, err := store.Signup(ctx, "gateway-owner@example.com", "correct horse battery staple", "", false)
	if err != nil {
		t.Fatal(err)
	}
	system, err := sdk.NewSystem("gateway-api", "run an api").OnHost("c1", 1, 1024, 256).WithM1("ignored").Provide(sdk.SystemService{Name: "web", Kind: "application", Isolation: "process", Instances: 1, Networking: "public", Resources: sdk.ServiceResources{VCPU: 1, MemoryMiB: 256}, Readiness: sdk.Readiness{Protocol: "http", Port: 8080}}).Build()
	if err != nil {
		t.Fatal(err)
	}
	system, err = canonicalizeSystemForWorkspace(workspace.ID, system)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.PutSystem(ctx, workspace.ID, system); err != nil {
		t.Fatal(err)
	}
	enrollment, err := store.CreateNodeEnrollment(ctx, workspace.ID, system.Metadata.Name, system.Spec.M1.Prefix)
	if err != nil {
		t.Fatal(err)
	}
	engine := &fakeNodeGatewayEngine{}
	server := httptest.NewTLSServer(NewHTTPServer(&Service{Store: store, NodeGateway: engine}, HTTPConfig{}))
	defer server.Close()
	exchange, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/v1/node/enrollments/"+enrollment.ID+"/exchange", nil)
	if err != nil {
		t.Fatal(err)
	}
	exchange.Header.Set("Authorization", "Bearer "+enrollment.EnrollmentToken)
	response, err := server.Client().Do(exchange)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var credential NodeCredential
	if response.StatusCode != http.StatusOK {
		t.Fatalf("exchange HTTP %d", response.StatusCode)
	}
	if err := json.NewDecoder(response.Body).Decode(&credential); err != nil {
		t.Fatal(err)
	}
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/v1/node/snapshot", nil)
	request.Header.Set("Authorization", "Bearer "+credential.NodeToken)
	response, err = server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.Header.Get("ETag") != `"generation-one"` {
		t.Fatalf("snapshot HTTP %d etag=%q", response.StatusCode, response.Header.Get("ETag"))
	}
	objectDigest := strings.Repeat("a", 64)
	for _, objectPath := range []string{"manifests", "blobs"} {
		request, _ = http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/v1/node/"+objectPath+"/"+objectDigest, nil)
		request.Header.Set("Authorization", "Bearer "+credential.NodeToken)
		response, err = server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("%s HTTP %d", objectPath, response.StatusCode)
		}
	}
	observed := `{"schemaVersion":"v1","system":"gateway-api","phase":"running","restarts":0,"publicPort":8080,"healthy":true,"updatedAt":"2026-09-01T00:00:00Z"}`
	request, _ = http.NewRequestWithContext(ctx, http.MethodPut, server.URL+"/v1/node/observed", strings.NewReader(observed))
	request.Header.Set("Authorization", "Bearer "+credential.NodeToken)
	request.Header.Set("Content-Type", "application/json")
	response, err = server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || engine.observed.System != "gateway-api" {
		t.Fatalf("observed HTTP %d value=%#v", response.StatusCode, engine.observed)
	}
}

func TestNodeGatewayRejectsUntrustedForwardedHTTP(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "http://control.example/v1/node/snapshot", nil)
	r.RemoteAddr = "198.51.100.9:443"
	r.Header.Set("X-Forwarded-Proto", "https")
	if nodeRequestIsHTTPS(r) {
		t.Fatal("trusted forwarded scheme from a public peer")
	}
	r.RemoteAddr = "127.0.0.1:53000"
	if !nodeRequestIsHTTPS(r) {
		t.Fatal("did not trust loopback reverse proxy")
	}
}

func TestNodeGatewayWatchWakesOnChangeAndTimesOut(t *testing.T) {
	store := integrationStore(t)
	ctx := context.Background()
	_, workspace, _, err := store.Signup(ctx, "gateway-watch-owner@example.com", "correct horse battery staple", "", false)
	if err != nil {
		t.Fatal(err)
	}
	system, err := sdk.NewSystem("gateway-watch", "run an api").OnHost("c1", 1, 1024, 256).WithM1("ignored").Provide(sdk.SystemService{Name: "web", Kind: "application", Isolation: "process", Instances: 1, Networking: "public", Resources: sdk.ServiceResources{VCPU: 1, MemoryMiB: 256}, Readiness: sdk.Readiness{Protocol: "http", Port: 8080}}).Build()
	if err != nil {
		t.Fatal(err)
	}
	system, err = canonicalizeSystemForWorkspace(workspace.ID, system)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.PutSystem(ctx, workspace.ID, system); err != nil {
		t.Fatal(err)
	}
	enrollment, err := store.CreateNodeEnrollment(ctx, workspace.ID, system.Metadata.Name, system.Spec.M1.Prefix)
	if err != nil {
		t.Fatal(err)
	}
	engine := &fakeNodeGatewayEngine{generation: "one"}
	service := &Service{Store: store, NodeGateway: engine}
	server := httptest.NewTLSServer(NewHTTPServer(service, HTTPConfig{}))
	defer server.Close()
	exchange, _ := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/v1/node/enrollments/"+enrollment.ID+"/exchange", nil)
	exchange.Header.Set("Authorization", "Bearer "+enrollment.EnrollmentToken)
	response, err := server.Client().Do(exchange)
	if err != nil {
		t.Fatal(err)
	}
	var credential NodeCredential
	if response.StatusCode != http.StatusOK {
		t.Fatalf("exchange HTTP %d", response.StatusCode)
	}
	if err := json.NewDecoder(response.Body).Decode(&credential); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()

	type watchResult struct {
		status int
		etag   string
		err    error
	}
	resultCh := make(chan watchResult, 1)
	go func() {
		request, _ := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/v1/node/watch?since=one", nil)
		request.Header.Set("Authorization", "Bearer "+credential.NodeToken)
		response, err := server.Client().Do(request)
		if err != nil {
			resultCh <- watchResult{err: err}
			return
		}
		defer response.Body.Close()
		resultCh <- watchResult{status: response.StatusCode, etag: response.Header.Get("ETag")}
	}()
	key := nodeWatchKey{workspaceID: workspace.ID, system: system.Metadata.Name}
	deadline := time.Now().Add(time.Second)
	for {
		service.nodeWatchMu.Lock()
		listening := len(service.nodeWatchListeners[key])
		service.nodeWatchMu.Unlock()
		if listening == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("watch did not subscribe")
		}
		time.Sleep(time.Millisecond)
	}
	engine.setGeneration("two")
	service.NotifyNodeChanged(workspace.ID, system.Metadata.Name)
	select {
	case result := <-resultCh:
		if result.err != nil {
			t.Fatal(result.err)
		}
		if result.status != http.StatusOK || result.etag != `"two"` {
			t.Fatalf("watch change HTTP %d etag=%q", result.status, result.etag)
		}
	case <-time.After(time.Second):
		t.Fatal("watch did not wake after node state notification")
	}

	oldTimeout := nodeWatchTimeout
	nodeWatchTimeout = 30 * time.Millisecond
	defer func() { nodeWatchTimeout = oldTimeout }()
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/v1/node/watch?since=two", nil)
	request.Header.Set("Authorization", "Bearer "+credential.NodeToken)
	started := time.Now()
	response, err = server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNotModified || response.Header.Get("ETag") != `"two"` || time.Since(started) > time.Second {
		t.Fatalf("watch timeout HTTP %d etag=%q elapsed=%v", response.StatusCode, response.Header.Get("ETag"), time.Since(started))
	}
}
