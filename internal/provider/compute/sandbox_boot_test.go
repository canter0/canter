package compute

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

func TestCreateManagedSandboxBootPolicy(t *testing.T) {
	const groupID = "01234567-89ab-cdef-0123-456789abcdef"
	for _, tc := range []struct {
		name           string
		missingProject bool
		lookupFailure  bool
		valid          bool
		mutate         func(map[string]any, []map[string]any, map[string]any)
	}{
		{name: "valid", valid: true},
		{name: "lookup-failure", lookupFailure: true},
		{name: "unknown-project", missingProject: true},
		{name: "nil-list", mutate: func(g map[string]any, r []map[string]any, out map[string]any) { out["security_groups"] = nil }},
		{name: "missing-list", mutate: func(g map[string]any, r []map[string]any, out map[string]any) { delete(out, "security_groups") }},
		{name: "pagination", mutate: func(g map[string]any, r []map[string]any, out map[string]any) {
			out["security_groups_links"] = []map[string]string{{"rel": "next"}}
		}},
		{name: "duplicates", mutate: func(g map[string]any, r []map[string]any, out map[string]any) {
			out["security_groups"] = []map[string]any{g, g}
		}},
		{name: "name-mismatch", mutate: func(g map[string]any, r []map[string]any, out map[string]any) { g["name"] = "other" }},
		{name: "description-mismatch", mutate: func(g map[string]any, r []map[string]any, out map[string]any) { g["description"] = "other" }},
		{name: "project-mismatch", mutate: func(g map[string]any, r []map[string]any, out map[string]any) { g["project_id"] = "project-2" }},
		{name: "shared", mutate: func(g map[string]any, r []map[string]any, out map[string]any) { g["shared"] = true }},
		{name: "invalid-id", mutate: func(g map[string]any, r []map[string]any, out map[string]any) { g["id"] = "not-a-uuid" }},
		{name: "missing-rules", mutate: func(g map[string]any, r []map[string]any, out map[string]any) { delete(g, "security_group_rules") }},
		{name: "one-rule", mutate: func(g map[string]any, r []map[string]any, out map[string]any) { g["security_group_rules"] = r[:1] }},
		{name: "inbound", mutate: func(g map[string]any, r []map[string]any, out map[string]any) { r[0]["direction"] = "ingress" }},
		{name: "mismatched-rule-group", mutate: func(g map[string]any, r []map[string]any, out map[string]any) { r[0]["security_group_id"] = "other" }},
		{name: "duplicate-family", mutate: func(g map[string]any, r []map[string]any, out map[string]any) { r[1]["ethertype"] = "IPv4" }},
		{name: "unknown-family", mutate: func(g map[string]any, r []map[string]any, out map[string]any) { r[1]["ethertype"] = "other" }},
		{name: "protocol", mutate: func(g map[string]any, r []map[string]any, out map[string]any) { r[0]["protocol"] = "tcp" }},
		{name: "minimum-port", mutate: func(g map[string]any, r []map[string]any, out map[string]any) { r[0]["port_range_min"] = 443 }},
		{name: "maximum-port", mutate: func(g map[string]any, r []map[string]any, out map[string]any) { r[0]["port_range_max"] = 443 }},
		{name: "remote-group", mutate: func(g map[string]any, r []map[string]any, out map[string]any) { r[0]["remote_group_id"] = groupID }},
		{name: "remote-address-group", mutate: func(g map[string]any, r []map[string]any, out map[string]any) {
			r[0]["remote_address_group_id"] = groupID
		}},
		{name: "remote-prefix", mutate: func(g map[string]any, r []map[string]any, out map[string]any) { r[0]["remote_ip_prefix"] = "0.0.0.0/0" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rule := func(family string) map[string]any {
				return map[string]any{
					"security_group_id": groupID, "direction": "egress", "ethertype": family,
					"protocol": nil, "port_range_min": nil, "port_range_max": nil,
					"remote_group_id": nil, "remote_address_group_id": nil, "remote_ip_prefix": nil,
				}
			}
			rules := []map[string]any{rule("IPv4"), rule("IPv6")}
			group := map[string]any{
				"id": groupID, "name": sandboxBootGroupName, "description": sandboxBootDescription,
				"project_id": "project-1", "shared": false, "security_group_rules": rules,
			}
			response := map[string]any{"security_groups": []map[string]any{group}}
			if tc.mutate != nil {
				tc.mutate(group, rules, response)
			}
			var authCalls, lookupCalls, createCalls atomic.Int32
			captured := make(chan map[string]any, 1)
			var server *httptest.Server
			server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodPost && r.URL.Path == "/v3/auth/tokens":
					authCalls.Add(1)
					project := "project-1"
					if tc.missingProject {
						project = ""
					}
					endpoint := []map[string]string{{"interface": "public", "region": "test-region", "url": server.URL}}
					w.Header().Set("X-Subject-Token", "test")
					w.WriteHeader(http.StatusCreated)
					_ = json.NewEncoder(w).Encode(map[string]any{"token": map[string]any{
						"expires_at": time.Now().Add(time.Hour), "project": map[string]string{"id": project},
						"catalog": []map[string]any{
							{"type": "compute", "endpoints": endpoint},
							{"type": "image", "endpoints": endpoint},
							{"type": "network", "endpoints": endpoint},
						},
					}})
				case r.Method == http.MethodGet && r.URL.Path == "/v2.0/security-groups":
					lookupCalls.Add(1)
					want := url.Values{"name": {sandboxBootGroupName}, "project_id": {"project-1"}}
					if !reflect.DeepEqual(r.URL.Query(), want) || r.Header.Get("X-Auth-Token") != "test" {
						t.Errorf("unexpected lookup query or token")
						http.Error(w, "unexpected lookup", http.StatusBadRequest)
						return
					}
					if tc.lookupFailure {
						http.Error(w, "unavailable", http.StatusServiceUnavailable)
						return
					}
					_ = json.NewEncoder(w).Encode(response)
				case r.Method == http.MethodPost && r.URL.Path == "/servers":
					createCalls.Add(1)
					var body struct {
						Server map[string]any `json:"server"`
					}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode server request: %v", err)
						http.Error(w, "invalid request", http.StatusBadRequest)
						return
					}
					select {
					case captured <- body.Server:
					default:
						t.Errorf("duplicate server request")
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"server": map[string]string{"id": "server-1", "status": "BUILD"}})
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					http.Error(w, "unexpected request", http.StatusBadRequest)
				}
			}))
			defer server.Close()

			client := &Client{http: server.Client(), config: config{AuthURL: server.URL, Region: "test-region"}}
			created, err := client.CreateManaged(context.Background(), ManagedServerRequest{
				Name: "sandbox", Sandbox: "sandbox", FlavorID: "shape", ImageID: "image", NetworkID: "network", UserData: "boot", ConfigDrive: true,
			})
			if tc.valid {
				if err != nil || created.ID != "server-1" {
					t.Fatalf("create: server=%+v err=%v", created, err)
				}
				payload := <-captured
				wantGroups := []any{map[string]any{"name": groupID}}
				if payload["config_drive"] != true || !reflect.DeepEqual(payload["security_groups"], wantGroups) {
					t.Fatalf("unexpected create payload: %v", payload)
				}
			} else if err == nil || err.Error() != "sandbox boot policy could not be verified" {
				t.Fatalf("invalid policy error=%v", err)
			}
			wantLookups := int32(1)
			if tc.missingProject {
				wantLookups = 0
			}
			wantCreates := int32(0)
			if tc.valid {
				wantCreates = 1
			}
			if authCalls.Load() != 1 || lookupCalls.Load() != wantLookups || createCalls.Load() != wantCreates {
				t.Fatalf("auth=%d lookups=%d creates=%d", authCalls.Load(), lookupCalls.Load(), createCalls.Load())
			}
		})
	}
}
