package compute

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestConfiguredProviderURLValidation(t *testing.T) {
	for _, tc := range []struct {
		url  string
		want bool
	}{
		{"https://compute.example/v3", true},
		{"http://127.0.0.1:5000", true},
		{"http://compute.example", false},
		{"https://user:secret@compute.example", false},
		{"https://compute.example/?token=secret", false},
		{"https://compute.example/#fragment", false},
	} {
		if got := validProviderURL(tc.url); got != tc.want {
			t.Errorf("validProviderURL(%q) = %v, want %v", tc.url, got, tc.want)
		}
	}
}

func TestNormalizeImage(t *testing.T) {
	if normalizeImage("Ubuntu-24.04-amd64") != normalizeImage("ubuntu-24.04") {
		t.Fatal("public image alias does not resolve to the provider-neutral form")
	}
}

func TestComputeRequestsDoNotForwardAuthTokenOnRedirect(t *testing.T) {
	var redirected atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirected.Add(1)
		if token := r.Header.Get("X-Auth-Token"); token != "" {
			t.Errorf("redirect target received auth token")
		}
	}))
	defer target.Close()

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/collect", http.StatusTemporaryRedirect)
	}))
	defer origin.Close()

	client := &Client{http: providerHTTPClient(time.Second), session: session{Token: "secret-test-token", ComputeURL: origin.URL, Expires: time.Now().Add(time.Hour)}}
	err := client.get(context.Background(), origin.URL+"/servers", &struct{}{})
	var responseErr *HTTPError
	if !errors.As(err, &responseErr) || responseErr.StatusCode != http.StatusTemporaryRedirect {
		t.Fatalf("redirect response error = %v", err)
	}
	if redirected.Load() != 0 {
		t.Fatalf("redirect target received %d requests", redirected.Load())
	}
}

func TestComputeJSONResponseIsBounded(t *testing.T) {
	body := `{"servers":[]}` + strings.Repeat(" ", maxProviderJSONBody)
	var result struct {
		Servers []Server `json:"servers"`
	}
	if err := decodeProviderJSON(strings.NewReader(body), &result); err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Fatalf("oversized response error = %v", err)
	}
}

func TestComputeDeleteDoesNotReflectProviderBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/servers/server-1" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("provider-private-token"))
	}))
	defer server.Close()

	client := &Client{http: server.Client(), session: session{Token: "test", ComputeURL: server.URL, Expires: time.Now().Add(time.Hour)}}
	err := client.Delete(context.Background(), "server-1")
	var responseErr *HTTPError
	if !errors.As(err, &responseErr) || responseErr.StatusCode != http.StatusInternalServerError {
		t.Fatalf("delete response error = %v", err)
	}
	if strings.Contains(err.Error(), "provider-private-token") {
		t.Fatalf("provider response body was reflected: %v", err)
	}
}

func TestDeleteSecurityPolicyTreatsNotFoundAsDeleted(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/v2.0/security-groups/already-gone" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		http.Error(w, `{"NeutronError":{"type":"SecurityGroupNotFound"}}`, http.StatusNotFound)
	}))
	defer server.Close()

	client := &Client{http: server.Client(), session: session{Token: "test", NetworkURL: server.URL, Expires: time.Now().Add(time.Hour)}}
	if err := client.DeleteSecurityPolicy(context.Background(), "already-gone"); err != nil {
		t.Fatalf("idempotent delete failed: %v", err)
	}
}

func TestDeleteSecurityPolicyRetriesConflict(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) == 1 {
			http.Error(w, "still attached", http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client := &Client{http: server.Client(), session: session{Token: "test", NetworkURL: server.URL, Expires: time.Now().Add(time.Hour)}}
	if err := client.DeleteSecurityPolicy(context.Background(), "eventually-gone"); err != nil {
		t.Fatal(err)
	}
	if attempts.Load() != 2 {
		t.Fatalf("got %d attempts, want 2", attempts.Load())
	}
}

func TestCreateManagedWritesDeterministicIntentMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/servers" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		var payload struct {
			Server struct {
				Metadata map[string]string `json:"metadata"`
			} `json:"server"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		want := map[string]string{"canter.managed": "true", "canter.sandbox": "demo", "canter.operation": "op-1", "canter.resource": "canter-demo-1"}
		for key, value := range want {
			if payload.Server.Metadata[key] != value {
				t.Fatalf("metadata[%q]=%q, want %q", key, payload.Server.Metadata[key], value)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"server": map[string]string{"id": "server-1", "name": "canter-demo-1", "status": "BUILD"}})
	}))
	defer server.Close()

	client := &Client{http: server.Client(), session: session{Token: "test", ComputeURL: server.URL, Expires: time.Now().Add(time.Hour)}}
	created, err := client.CreateManaged(context.Background(), ManagedServerRequest{Name: "canter-demo-1", Sandbox: "demo", OperationID: "op-1", FlavorID: "shape", ImageID: "image", NetworkID: "network", UserData: "boot"})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "server-1" {
		t.Fatalf("created=%+v", created)
	}
}

func TestCreateManagedConfigDriveTransport(t *testing.T) {
	captured := make(chan map[string]any, 2)
	var requests atomic.Int32
	var lookups atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/v2.0/security-groups" {
			lookups.Add(1)
			if len(r.URL.Query()) != 2 || r.URL.Query().Get("name") != sandboxBootGroupName || r.URL.Query().Get("project_id") != "project-1" {
				t.Errorf("unexpected security group query: %s", r.URL.RawQuery)
				http.Error(w, "unexpected query", http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"security_groups":[]}`))
			return
		}
		requests.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/servers" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		var body struct {
			Server map[string]any `json:"server"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		select {
		case captured <- body.Server:
		default:
			t.Errorf("too many server requests")
		}
		if err := json.NewEncoder(w).Encode(map[string]any{"server": map[string]string{"id": "server-1", "name": "canter-demo-1", "status": "BUILD"}}); err != nil {
			t.Errorf("encode response: %v", err)
		}
	}))
	defer server.Close()

	client := &Client{http: server.Client(), session: session{Token: "test", ComputeURL: server.URL, NetworkURL: server.URL, ProjectID: "project-1", Expires: time.Now().Add(time.Hour)}}
	const script = "#!/bin/sh\necho boot\n"
	for _, enabled := range []bool{false, true} {
		_, err := client.CreateManaged(context.Background(), ManagedServerRequest{Name: "canter-demo-1", Sandbox: "demo", OperationID: "op-1", FlavorID: "shape", ImageID: "image", NetworkID: "network", UserData: script, ConfigDrive: enabled})
		if err != nil {
			t.Fatal(err)
		}
		got := <-captured
		flag, present := got["config_drive"]
		if present != enabled || enabled && flag != true || got["user_data"] != base64.StdEncoding.EncodeToString([]byte(script)) {
			t.Fatalf("unexpected boot transport: enabled=%v payload=%v", enabled, got)
		}
		if _, present := got["security_groups"]; present {
			t.Fatalf("unexpected security groups for enabled=%v", enabled)
		}
		wantLookups := int32(0)
		if enabled {
			wantLookups = 1
		}
		if lookups.Load() != wantLookups {
			t.Fatalf("lookups=%d, want %d for enabled=%v", lookups.Load(), wantLookups, enabled)
		}
	}
	if requests.Load() != 2 {
		t.Fatalf("got %d provider requests, want 2", requests.Load())
	}
}

func TestFindManagedServersFiltersExactIntentAndSorts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/servers/detail" || r.URL.Query().Get("name") != "canter-demo-1" {
			t.Fatalf("unexpected request %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
		}
		managed := func(id, name, sandbox, operation, resource string) Server {
			return Server{ID: id, Name: name, Metadata: map[string]string{"canter.managed": "true", "canter.sandbox": sandbox, "canter.operation": operation, "canter.resource": resource}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"servers": []Server{
			managed("z", "canter-demo-1", "demo", "op-1", "canter-demo-1"),
			managed("ignored-name", "canter-demo-10", "demo", "op-1", "canter-demo-1"),
			managed("ignored-sandbox", "canter-demo-1", "other", "op-1", "canter-demo-1"),
			managed("a", "canter-demo-1", "demo", "op-1", "canter-demo-1"),
			managed("ignored-op", "canter-demo-1", "demo", "op-2", "canter-demo-1"),
		}})
	}))
	defer server.Close()

	client := &Client{http: server.Client(), session: session{Token: "test", ComputeURL: server.URL, Expires: time.Now().Add(time.Hour)}}
	matches, err := client.FindManagedServers(context.Background(), "demo", "op-1", "canter-demo-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 2 || matches[0].ID != "a" || matches[1].ID != "z" {
		t.Fatalf("matches=%+v", matches)
	}
}

func TestExposeTCPReconcilesAmbiguousCreateAndAttachResponses(t *testing.T) {
	groupExists, ruleExists, attached := false, false, false
	ownership := "sha256:test-owner"
	description := managedPolicyDescription(ownership)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2.0/ports":
			groups := []string{"default"}
			if attached {
				groups = append(groups, "group-1")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ports": []any{map[string]any{"id": "port-1", "security_groups": groups}}})
		case r.Method == http.MethodGet && r.URL.Path == "/v2.0/security-groups":
			groups := []any{}
			if groupExists {
				rules := []any{}
				if ruleExists {
					rules = append(rules, map[string]any{"id": "rule-1", "direction": "ingress", "protocol": "tcp", "port_range_min": 8080, "port_range_max": 8080})
				}
				groups = append(groups, map[string]any{"id": "group-1", "name": "canter-demo", "description": description, "security_group_rules": rules})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"security_groups": groups})
		case r.Method == http.MethodPost && r.URL.Path == "/v2.0/security-groups":
			groupExists = true
			http.Error(w, "response lost after create", http.StatusGatewayTimeout)
		case r.Method == http.MethodPost && r.URL.Path == "/v2.0/security-group-rules":
			ruleExists = true
			http.Error(w, "response lost after create", http.StatusGatewayTimeout)
		case r.Method == http.MethodPut && r.URL.Path == "/v2.0/ports/port-1":
			attached = true
			http.Error(w, "response lost after attach", http.StatusGatewayTimeout)
		default:
			t.Fatalf("unexpected request %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
		}
	}))
	defer server.Close()

	client := &Client{http: server.Client(), session: session{Token: "test", NetworkURL: server.URL, Expires: time.Now().Add(time.Hour)}}
	policy, err := client.ExposeManagedTCP(context.Background(), ManagedTCPExposureRequest{ServerID: "server-1", Name: "canter-demo", Ownership: ownership, Port: 8080})
	if err != nil {
		t.Fatal(err)
	}
	if policy.ID != "group-1" || policy.RuleID != "rule-1" || policy.PortID != "port-1" || !attached {
		t.Fatalf("policy=%+v attached=%t", policy, attached)
	}
}

func TestExposeTCPRejectsDuplicateManagedPolicies(t *testing.T) {
	ownership := "sha256:test-owner"
	description := managedPolicyDescription(ownership)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2.0/ports":
			_ = json.NewEncoder(w).Encode(map[string]any{"ports": []any{map[string]any{"id": "port-1"}}})
		case "/v2.0/security-groups":
			_ = json.NewEncoder(w).Encode(map[string]any{"security_groups": []any{
				map[string]any{"id": "group-1", "name": "canter-demo", "description": description}, map[string]any{"id": "group-2", "name": "canter-demo", "description": description},
			}})
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	client := &Client{http: server.Client(), session: session{Token: "test", NetworkURL: server.URL, Expires: time.Now().Add(time.Hour)}}
	_, err := client.ExposeManagedTCP(context.Background(), ManagedTCPExposureRequest{ServerID: "server-1", Name: "canter-demo", Ownership: ownership, Port: 8080})
	if !IsDuplicateManagedResource(err) {
		t.Fatalf("err=%v", err)
	}
}

func TestManagedExposureNeverAdoptsNameOnlyPolicy(t *testing.T) {
	ownership := "sha256:workspace-owner"
	description := managedPolicyDescription(ownership)
	createdDescription := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2.0/ports":
			_ = json.NewEncoder(w).Encode(map[string]any{"ports": []any{map[string]any{"id": "port-1", "security_groups": []string{"default"}}}})
		case r.Method == http.MethodGet && r.URL.Path == "/v2.0/security-groups":
			_ = json.NewEncoder(w).Encode(map[string]any{"security_groups": []any{map[string]any{"id": "foreign", "name": "canter-demo-abcd", "description": "unmanaged"}}})
		case r.Method == http.MethodPost && r.URL.Path == "/v2.0/security-groups":
			var payload struct {
				SecurityGroup map[string]string `json:"security_group"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			createdDescription = payload.SecurityGroup["description"]
			_ = json.NewEncoder(w).Encode(map[string]any{"security_group": map[string]any{"id": "owned", "name": "canter-demo-abcd", "description": description}})
		case r.Method == http.MethodPost && r.URL.Path == "/v2.0/security-group-rules":
			_ = json.NewEncoder(w).Encode(map[string]any{"security_group_rule": map[string]any{"id": "rule-1"}})
		case r.Method == http.MethodPut && r.URL.Path == "/v2.0/ports/port-1":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()
	client := &Client{http: server.Client(), session: session{Token: "test", NetworkURL: server.URL, Expires: time.Now().Add(time.Hour)}}
	policy, err := client.ExposeManagedTCP(context.Background(), ManagedTCPExposureRequest{ServerID: "server-1", Name: "canter-demo-abcd", Ownership: ownership, Port: 8080})
	if err != nil {
		t.Fatal(err)
	}
	if policy.ID != "owned" || createdDescription != description {
		t.Fatalf("policy=%+v description=%q", policy, createdDescription)
	}
}

func TestManagedExposureReturnsTerminalAmbiguityWhenGroupInvisible(t *testing.T) {
	var creates atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2.0/ports":
			_ = json.NewEncoder(w).Encode(map[string]any{"ports": []any{map[string]any{"id": "port-1"}}})
		case r.Method == http.MethodGet && r.URL.Path == "/v2.0/security-groups":
			_ = json.NewEncoder(w).Encode(map[string]any{"security_groups": []any{}})
		case r.Method == http.MethodPost && r.URL.Path == "/v2.0/security-groups":
			creates.Add(1)
			http.Error(w, "response lost", http.StatusGatewayTimeout)
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()
	client := &Client{http: server.Client(), session: session{Token: "test", NetworkURL: server.URL, Expires: time.Now().Add(time.Hour)}}
	_, err := client.ExposeManagedTCP(context.Background(), ManagedTCPExposureRequest{ServerID: "server-1", Name: "canter-demo-abcd", Ownership: "sha256:owner", Port: 8080})
	if !IsAmbiguousManagedResource(err) || creates.Load() != 1 {
		t.Fatalf("err=%v creates=%d", err, creates.Load())
	}
}

func TestManagedExposureReturnsTerminalAmbiguityWhenRuleInvisible(t *testing.T) {
	var creates atomic.Int32
	ownership := "sha256:owner"
	description := managedPolicyDescription(ownership)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2.0/ports":
			_ = json.NewEncoder(w).Encode(map[string]any{"ports": []any{map[string]any{"id": "port-1"}}})
		case r.Method == http.MethodGet && r.URL.Path == "/v2.0/security-groups":
			_ = json.NewEncoder(w).Encode(map[string]any{"security_groups": []any{map[string]any{"id": "owned", "name": "canter-demo-abcd", "description": description, "security_group_rules": []any{}}}})
		case r.Method == http.MethodPost && r.URL.Path == "/v2.0/security-group-rules":
			creates.Add(1)
			http.Error(w, "response lost", http.StatusGatewayTimeout)
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()
	client := &Client{http: server.Client(), session: session{Token: "test", NetworkURL: server.URL, Expires: time.Now().Add(time.Hour)}}
	_, err := client.ExposeManagedTCP(context.Background(), ManagedTCPExposureRequest{ServerID: "server-1", Name: "canter-demo-abcd", Ownership: ownership, Port: 8080})
	if !IsAmbiguousManagedResource(err) || creates.Load() != 1 {
		t.Fatalf("err=%v creates=%d", err, creates.Load())
	}
}

func TestResolveSizeUsesAllDimensionsAndPreservesClassResolution(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/flavors/detail":
			_, _ = w.Write([]byte(`{"flavors":[{"id":"small","name":"small","vcpus":2,"ram":4096,"disk":40},{"id":"fits","name":"fits","vcpus":2,"ram":8192,"disk":80}]}`))
		case "/v2/images":
			_, _ = w.Write([]byte(`{"images":[{"id":"ubuntu","name":"Ubuntu-24.04-amd64","status":"active"}]}`))
		case "/v2.0/networks":
			_, _ = w.Write([]byte(`{"networks":[{"id":"network","name":"public","status":"ACTIVE","router:external":true}]}`))
		default:
			t.Fatalf("unexpected catalog request %s", r.URL.Path)
		}
	}))
	defer server.Close()
	client := &Client{http: server.Client(), session: session{Token: "test", ComputeURL: server.URL, ImageURL: server.URL, NetworkURL: server.URL, Expires: time.Now().Add(time.Hour)}}
	shape, _, _, err := client.ResolveSize(context.Background(), 2, 4096, 80, "ubuntu-24.04")
	if err != nil || shape.ID != "fits" {
		t.Fatalf("disk target ignored: %+v %v", shape, err)
	}
	if _, _, _, err = client.ResolveSize(context.Background(), 4, 4096, 80, "ubuntu-24.04"); err == nil {
		t.Fatal("unavailable CPU target silently reduced")
	}
	shape, _, _, err = client.Resolve(context.Background(), "c1", "ubuntu-24.04")
	if err != nil || shape.ID != "small" {
		t.Fatalf("existing class mapping changed: %+v %v", shape, err)
	}
}

func waitClient(server *httptest.Server) *Client {
	return &Client{http: providerHTTPClient(300 * time.Millisecond), session: session{Token: "t", ComputeURL: server.URL, Expires: time.Now().Add(time.Hour)}}
}

func TestWaitActiveRetriesTransientErrors(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			w.WriteHeader(http.StatusServiceUnavailable)
		case 2:
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			fmt.Fprintf(w, `{"server":{"id":"s1","status":"ACTIVE","name":"vm"}}`)
		}
	}))
	defer server.Close()
	got, err := waitClient(server).WaitActive(context.Background(), "s1")
	if err != nil || got.Status != "ACTIVE" {
		t.Fatalf("transient errors must be retried: %v %v", got, err)
	}
	if calls.Load() < 3 {
		t.Fatalf("expected retries, got %d calls", calls.Load())
	}
}

func TestWaitActiveReturnsImmediatelyOnNotFound(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	_, err := waitClient(server).WaitActive(context.Background(), "s1")
	if !IsNotFound(err) || calls.Load() != 1 {
		t.Fatalf("404 must return immediately: %v calls=%d", err, calls.Load())
	}
}

func TestWaitActiveReturnsImmediatelyOnErrorStatus(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprintf(w, `{"server":{"id":"s1","status":"ERROR","name":"vm","fault":{"code":500,"message":"spawn failed"}}}`)
	}))
	defer server.Close()
	_, err := waitClient(server).WaitActive(context.Background(), "s1")
	if err == nil || !strings.Contains(err.Error(), "spawn failed") || calls.Load() != 1 {
		t.Fatalf("ERROR must return immediately: %v calls=%d", err, calls.Load())
	}
}

func TestWaitActiveContextDeadlineWrapsTransient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	_, err := waitClient(server).WaitActive(ctx, "s1")
	var responseErr *HTTPError
	if !errors.As(err, &responseErr) || responseErr.StatusCode != http.StatusBadGateway {
		t.Fatalf("deadline during transients must wrap the cause: %v", err)
	}
}

func TestWithRegionPinsOnlyTheRegion(t *testing.T) {
	base := &Client{config: config{AuthURL: "https://identity.example/v3", Username: "u", Region: "eu-west2"}, http: providerHTTPClient(time.Second)}
	pinned := base.WithRegion("eu-north1")
	if pinned.config.Region != "eu-north1" || base.config.Region != "eu-west2" || pinned.config.AuthURL != base.config.AuthURL || pinned.http != base.http {
		t.Fatalf("WithRegion changed more than the region: %+v %+v", base.config, pinned.config)
	}
}

func TestValidateUserDataBoundsEncodedSize(t *testing.T) {
	if err := ValidateUserData(strings.Repeat("a", 49149)); err != nil {
		t.Fatalf("49149 raw bytes must fit the encoded limit: %v", err)
	}
	if err := ValidateUserData(strings.Repeat("a", 49150)); err == nil {
		t.Fatal("49150 raw bytes must exceed the encoded provider limit")
	}
}

func TestCreateManagedRejectsOversizedUserDataBeforeAnyRequest(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
	}))
	defer server.Close()
	client := &Client{http: server.Client(), session: session{Token: "test", ComputeURL: server.URL, Expires: time.Now().Add(time.Hour)}}
	_, err := client.CreateManaged(context.Background(), ManagedServerRequest{Name: "vm", Sandbox: "demo", FlavorID: "f", ImageID: "i", NetworkID: "n", UserData: strings.Repeat("a", 49150)})
	if err == nil || !strings.Contains(err.Error(), "user-data") {
		t.Fatalf("err=%v", err)
	}
	if requests.Load() != 0 {
		t.Fatalf("provider received %d requests for an impossible create", requests.Load())
	}
}

func catalogTestServer(t *testing.T, flavors, images, networks string, imageDetails map[string]string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/flavors/detail":
			_, _ = w.Write([]byte(flavors))
		case r.URL.Path == "/v2/images":
			_, _ = w.Write([]byte(images))
		case strings.HasPrefix(r.URL.Path, "/v2/images/"):
			body, ok := imageDetails[strings.TrimPrefix(r.URL.Path, "/v2/images/")]
			if !ok {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			_, _ = w.Write([]byte(body))
		case r.URL.Path == "/v2.0/networks":
			_, _ = w.Write([]byte(networks))
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

const catalogFlavors = `{"flavors":[{"id":"big","name":"big","vcpus":4,"ram":16384,"disk":160},{"id":"small","name":"small","vcpus":2,"ram":4096,"disk":40}]}`
const catalogNetworks = `{"networks":[{"id":"network","name":"public","status":"ACTIVE","router:external":true}]}`

func catalogClient(server *httptest.Server) *Client {
	return &Client{http: server.Client(), session: session{Token: "test", ComputeURL: server.URL, ImageURL: server.URL, NetworkURL: server.URL, Expires: time.Now().Add(time.Hour)}}
}

func TestResolvePinnedUsesExactIDsUnaffectedByOrdering(t *testing.T) {
	server := catalogTestServer(t,
		catalogFlavors,
		`{"images":[{"id":"misleading","name":"Ubuntu-24.04-amd64-extended","status":"active"}]}`,
		catalogNetworks,
		map[string]string{"pinned-image": `{"id":"pinned-image","name":"Ubuntu 24.04","status":"active"}`},
	)
	shape, imageID, networks, err := catalogClient(server).ResolvePinned(context.Background(), "big", "pinned-image")
	if err != nil {
		t.Fatal(err)
	}
	if shape.ID != "big" || imageID != "pinned-image" || len(networks) != 1 || networks[0] != "network" {
		t.Fatalf("shape=%+v image=%s networks=%v", shape, imageID, networks)
	}
}

func TestResolvePinnedFailsClosedWithoutAliasFallback(t *testing.T) {
	server := catalogTestServer(t,
		catalogFlavors,
		`{"images":[{"id":"misleading","name":"Ubuntu-24.04-amd64","status":"active"}]}`,
		catalogNetworks,
		map[string]string{
			"pinned-image":   `{"id":"pinned-image","name":"Ubuntu 24.04","status":"active"}`,
			"inactive-image": `{"id":"inactive-image","name":"Ubuntu 24.04","status":"queued"}`,
			"other-image":    `{"id":"different","name":"Ubuntu 24.04","status":"active"}`,
		},
	)
	client := catalogClient(server)
	if _, _, _, err := client.ResolvePinned(context.Background(), "missing-flavor", "pinned-image"); err == nil {
		t.Fatal("unavailable pinned flavor fell back to catalog selection")
	}
	if _, _, _, err := client.ResolvePinned(context.Background(), "big", "missing-image"); err == nil {
		t.Fatal("missing pinned image fell back to alias selection")
	}
	if _, _, _, err := client.ResolvePinned(context.Background(), "big", "inactive-image"); err == nil {
		t.Fatal("inactive pinned image was accepted")
	}
	if _, _, _, err := client.ResolvePinned(context.Background(), "big", "other-image"); err == nil {
		t.Fatal("a different image id was substituted for the pin")
	}
	if _, _, _, err := client.ResolvePinned(context.Background(), "bad/id", "pinned-image"); err == nil {
		t.Fatal("unsafe pinned id reached the provider path")
	}
}

func TestResolveAliasPrefersExactNameOverMisleadingOrder(t *testing.T) {
	server := catalogTestServer(t,
		catalogFlavors,
		`{"images":[{"id":"listed-first","name":"Ubuntu-24.04-amd64-extended","status":"active"},{"id":"exact","name":"Ubuntu-24.04-amd64","status":"active"},{"id":"old","name":"old_ubuntu-24.04","status":"active"},{"id":"queued","name":"Ubuntu-24.04-beta","status":"queued"}]}`,
		catalogNetworks,
		nil,
	)
	shape, imageID, _, err := catalogClient(server).Resolve(context.Background(), "c1", "ubuntu-24.04")
	if err != nil {
		t.Fatal(err)
	}
	if shape.ID != "small" || imageID != "exact" {
		t.Fatalf("shape=%+v image=%s", shape, imageID)
	}
}

func TestResolveAliasRejectsAmbiguousMatches(t *testing.T) {
	ambiguous := catalogTestServer(t,
		catalogFlavors,
		`{"images":[{"id":"one","name":"Ubuntu-24.04-amd64","status":"active"},{"id":"two","name":"ubuntu_24.04_amd64","status":"active"}]}`,
		catalogNetworks,
		nil,
	)
	if _, _, _, err := catalogClient(ambiguous).Resolve(context.Background(), "c1", "ubuntu-24.04"); err == nil {
		t.Fatal("ambiguous exact image matches picked an arbitrary candidate")
	}
	ambiguousPartial := catalogTestServer(t,
		catalogFlavors,
		`{"images":[{"id":"one","name":"Ubuntu-24.04-amd64-2024","status":"active"},{"id":"two","name":"Ubuntu-24.04-amd64-2025","status":"active"}]}`,
		catalogNetworks,
		nil,
	)
	if _, _, _, err := catalogClient(ambiguousPartial).Resolve(context.Background(), "c1", "ubuntu-24.04"); err == nil {
		t.Fatal("ambiguous substring image matches picked an arbitrary candidate")
	}
	if _, _, _, err := catalogClient(ambiguousPartial).Resolve(context.Background(), "c1", "-"); err == nil {
		t.Fatal("an empty normalized alias matched everything")
	}
}

func TestResolveSizePinnedConcurrentCatalog(t *testing.T) {
	var calls atomic.Int32
	all := make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 3 {
			close(all)
		}
		select {
		case <-all:
		case <-ctx.Done():
			t.Error("catalog reads were serialized")
			return
		}
		switch r.URL.Path {
		case "/flavors/detail":
			fmt.Fprint(w, catalogFlavors)
		case "/v2.0/networks":
			fmt.Fprint(w, catalogNetworks)
		case "/v2/images/pinned":
			fmt.Fprint(w, `{"id":"pinned","status":"active"}`)
		default:
			t.Errorf("unexpected alias or other lookup: %s", r.URL.Path)
		}
	}))
	defer s.Close()
	shape, image, networks, err := catalogClient(s).ResolveSizePinned(ctx, 2, 4096, 40, "pinned")
	if err != nil || calls.Load() != 3 || shape.ID != "small" || image != "pinned" || len(networks) != 1 || networks[0] != "network" {
		t.Fatalf("catalog result: %+v %s %v %v", shape, image, networks, err)
	}
	if _, _, _, err = catalogClient(s).ResolveSizePinned(ctx, 2, 4096, 40, "../unsafe"); err == nil || calls.Load() != 3 {
		t.Fatal("invalid pin reached provider")
	}
}

func TestPrepareManagedTCPNeverAttachesOrEditsAnExistingPolicy(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(fmt.Sprint(existing), func(t *testing.T) {
			var writes atomic.Int32
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "GET /v2.0/ports":
					fmt.Fprint(w, `{"ports":[{"id":"port","security_groups":["boot"]}]}`)
				case "GET /v2.0/security-groups":
					if existing {
						fmt.Fprintf(w, `{"security_groups":[{"name":"ssh","id":"group","description":%q}]}`, managedPolicyDescription("owner"))
					} else {
						fmt.Fprint(w, `{"security_groups":[]}`)
					}
				case "POST /v2.0/security-groups":
					writes.Add(1)
					fmt.Fprint(w, `{"security_group":{"id":"group"}}`)
				case "POST /v2.0/security-group-rules":
					writes.Add(1)
					fmt.Fprint(w, `{"security_group_rule":{"id":"rule"}}`)
				default:
					t.Errorf("unexpected network mutation %s %s", r.Method, r.URL.Path)
				}
			}))
			defer s.Close()
			p, err := catalogClient(s).PrepareManagedTCP(context.Background(), ManagedTCPExposureRequest{ServerID: "vm", Name: "ssh", Ownership: "owner", Port: 22})
			if err != nil || p.ID != "group" || (existing && writes.Load() != 0) || (!existing && (writes.Load() != 2 || p.RuleID != "rule")) {
				t.Fatalf("preparation %+v writes=%d: %v", p, writes.Load(), err)
			}
		})
	}
}

func TestPreparedPolicyRequiresSameGroupPortAndRule(t *testing.T) {
	for _, changed := range []string{"port", "group", "rule", "absent"} {
		t.Run(changed, func(t *testing.T) {
			ids := map[string]string{"port": "port", "group": "group", "rule": "rule"}
			ids[changed] = "other"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" {
					t.Errorf("mutated network after %s changed: %s", changed, r.Method)
					w.WriteHeader(400)
					return
				}
				switch r.URL.Path {
				case "/v2.0/ports":
					fmt.Fprintf(w, `{"ports":[{"id":%q,"security_groups":["boot"]}]}`, ids["port"])
				case "/v2.0/security-groups":
					if changed == "absent" {
						fmt.Fprint(w, `{"security_groups":[]}`)
						return
					}
					fmt.Fprintf(w, `{"security_groups":[{"id":%q,"name":"ssh","description":%q,"security_group_rules":[{"id":%q,"direction":"ingress","protocol":"tcp","port_range_min":22,"port_range_max":22}]}]}`, ids["group"], managedPolicyDescription("owner"), ids["rule"])
				default:
					t.Errorf("unexpected lookup %s", r.URL.Path)
				}
			}))
			defer server.Close()
			_, err := catalogClient(server).ExposeManagedTCP(context.Background(), ManagedTCPExposureRequest{ServerID: "server", Name: "ssh", Port: 22, Ownership: "owner", Prepared: &SecurityPolicy{ID: "group", PortID: "port", RuleID: "rule", Port: 22}})
			if !IsAmbiguousManagedResource(err) {
				t.Fatalf("did not fail closed on %s: %v", changed, err)
			}
		})
	}
}

// lookupJoined reports when resolveSize has registered its waiter and is
// selecting between that result and the individual caller's cancellation.
type lookupJoined struct {
	context.Context
	joined chan struct{}
}

func (c lookupJoined) Done() <-chan struct{} {
	select {
	case c.joined <- struct{}{}:
	default:
	}
	return c.Context.Done()
}

func TestResolveSizeSharesOnlyConcurrentCatalogReads(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	var reads atomic.Int32
	release := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		select {
		case <-release:
		case <-ctx.Done():
			return
		}
		switch r.URL.Path {
		case "/flavors/detail":
			fmt.Fprint(w, catalogFlavors)
		case "/v2.0/networks":
			fmt.Fprint(w, catalogNetworks)
		case "/v2/images/pinned":
			fmt.Fprint(w, `{"id":"pinned","status":"active"}`)
		default:
			t.Errorf("unexpected lookup %s", r.URL.Path)
		}
	}))
	defer s.Close()
	client := catalogClient(s)
	start := func(parent context.Context) <-chan error {
		joined := make(chan struct{}, 1)
		out := make(chan error, 1)
		go func() {
			_, _, _, err := client.ResolveSizePinned(lookupJoined{parent, joined}, 2, 4096, 40, "pinned")
			out <- err
		}()
		select {
		case <-joined:
		case <-ctx.Done():
			t.Fatal("lookup was not registered")
		}
		return out
	}
	first, cancel := context.WithCancel(ctx)
	defer cancel()
	a, b := start(first), start(ctx)
	cancel()
	if err := <-a; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	close(release)
	if err := <-b; err != nil || reads.Load() != 3 {
		t.Fatalf("shared lookup: %v (%d reads)", err, reads.Load())
	}
	if err := <-start(ctx); err != nil || reads.Load() != 6 {
		t.Fatalf("subsequent lookup: %v (%d reads)", err, reads.Load())
	}
}
