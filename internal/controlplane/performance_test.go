package controlplane

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

func historyFixture(t testing.TB) (*HTTPServer, Conversation, string) {
	t.Helper()
	s, c, token := operatorFixture(t)
	// Fill the latest page with 25 pairs and five full batches of tool events.
	// Older pages exercise lookup cost independently of response size.
	_, err := s.pool.Exec(t.Context(), `
		UPDATE accounts SET onboarding_completed_at=now() WHERE email='operator@example.com';
		INSERT INTO operator_runs(id,conversation_id,request_id,model,status,created_at)
		SELECT 'run_'||i,'conv_test','request_'||i,'test','completed',
		       '2026-01-01'::timestamptz+i*interval '1 minute'
		FROM generate_series(1,20000) i;
		INSERT INTO operator_messages(id,conversation_id,run_id,role,content,created_at)
		SELECT role||id,conversation_id,id,role,role||' '||id,
		       created_at+CASE WHEN role='assistant' THEN interval '1 second' ELSE interval '0 seconds' END
		FROM operator_runs CROSS JOIN (VALUES ('user'),('assistant')) AS roles(role)
		WHERE conversation_id='conv_test';
		INSERT INTO operator_events(conversation_id,run_id,kind,data)
		SELECT 'conv_test','run_'||(19976+i/60),'tool',
		       jsonb_build_object('callId','call_'||i,'status','completed','name','canter_list_apps')
		FROM generate_series(0,1499) i;
		ANALYZE operator_runs;
		ANALYZE operator_messages;
		ANALYZE operator_events;`)
	if err != nil {
		t.Fatal(err)
	}
	return NewHTTPServer(&Service{Store: s}, HTTPConfig{PublicURL: "http://127.0.0.1:3131"}).(*HTTPServer), c, token
}

func BenchmarkHistory(b *testing.B) {
	h, c, token := historyFixture(b)
	b.Run("LatestOperatorRun", func(b *testing.B) {
		for b.Loop() {
			run, err := h.service.Store.LatestOperatorRun(b.Context(), c.ID)
			if err != nil || run == nil || run.ID != "run_20000" {
				b.Fatal(run, err)
			}
		}
	})
	base := "/v1/workspaces/" + c.WorkspaceID + "/"
	for _, route := range []string{
		"/healthz",
		"/readyz",
		"/v1/auth/providers",
		"/v1/me",
		"/v1/me/api-keys",
		"/v1/me/invites",
		"/v1/me/profile",
		"/v1/installations?workspaceId=" + c.WorkspaceID,
		"bootstrap",
		"activity",
		"audit",
		"changes",
		"systems",
		"initial-deployments",
		"tasks",
		"members",
		"conversations",
		"conversations/conv_test",
		"conversations/conv_test/events",
		"wrens",
		"rooms",
		"wren-projects",
		"wren-members",
		"wren-responsibilities",
		"computers",
		"sandboxes",
		"sandbox-templates",
		"sandbox-snapshots",
		"super-sandboxes",
		"ci",
		"memory",
		"plugins",
		"secrets",
		"customizations",
		"products",
		"billing",
		"vps",
	} {
		name, _, _ := strings.Cut(strings.TrimPrefix(route, "/"), "?")
		b.Run(name, func(b *testing.B) {
			path := route
			if route[0] != '/' {
				path = base + route
			}
			req := httptest.NewRequest("GET", path, nil)
			req.AddCookie(&http.Cookie{Name: h.humanCookieName(), Value: token})
			for b.Loop() {
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				if w.Code != http.StatusOK {
					b.Fatalf("%d: %s", w.Code, w.Body)
				}
			}
		})
	}
}

// Run only against a disposable test database and a local production web build.
// See scripts/benchmark-workspace.py for setup.
func TestWorkspaceBrowserPerformance(t *testing.T) {
	if os.Getenv("CANTER_BENCH_WEB") != "1" {
		t.Skip("opt-in browser benchmark")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:18680")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	h, _, token := historyFixture(t)
	server := &http.Server{Handler: h}
	defer server.Close()
	go server.Serve(listener)
	cmd := exec.CommandContext(t.Context(), "python3", "../../scripts/benchmark-workspace.py")
	cmd.Env = append(os.Environ(), "CANTER_TEST_SESSION="+token)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}

// BenchmarkLatestOperatorRunScale isolates history size from page size and
// browser rendering. The largest cases are stress tests, not typical accounts.
func BenchmarkLatestOperatorRunScale(b *testing.B) {
	s, c, _ := operatorFixture(b)
	for _, n := range []int{1, 100, 1000, 10000, 100000, 200000} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			ctx := b.Context()
			_, err := s.pool.Exec(ctx, `INSERT INTO operator_runs(id,conversation_id,request_id,model,status,created_at)
				SELECT 'run_'||i,$1,'request_'||i,'test','completed',
				       '2026-01-01'::timestamptz+i*interval '1 minute'
				FROM generate_series(1,$2::integer) i`, c.ID, n)
			if err != nil {
				b.Fatal(err)
			}
			if _, err = s.pool.Exec(ctx, "ANALYZE operator_runs"); err != nil {
				b.Fatal(err)
			}
			want := "run_" + strconv.Itoa(n)
			for b.Loop() {
				run, err := s.LatestOperatorRun(ctx, c.ID)
				if err != nil || run == nil || run.ID != want {
					b.Fatal(run, err)
				}
			}
			if _, err = s.pool.Exec(ctx, "TRUNCATE operator_runs CASCADE"); err != nil {
				b.Fatal(err)
			}
		})
	}
}
