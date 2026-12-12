package controlplane

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/canter0/canter/sdk"
)

func TestVPSCLIDeviceReview(t *testing.T) {
	gateway, stripe := newCLIStripeFixture(t)
	f := cliAuthTestFixture(t, gateway)
	engine := &vpsFakeEngine{}
	f.h.service.Engine = engine
	ctx := context.Background()
	stripe.cardMethods = []stripeCardMethod{cliCard("4242", time.Now().Year()+2)}
	if _, err := f.store.pool.Exec(ctx, `INSERT INTO workspace_billing(workspace_id,customer_id) VALUES('ws','cus_cli')`); err != nil {
		t.Fatal(err)
	}
	device, user := f.start(t)
	if code, _ := f.approve(t, f.cookie, user); code != http.StatusOK {
		t.Fatalf("login approval: %d", code)
	}
	_, reply := f.poll(t, device)
	token := reply["token"].(string)
	actor := sdk.ActorRef{Kind: "human", ID: "owner"}
	input := vpsTestRequest(t)
	key := strings.TrimSpace(input.SSHPublicKey)
	input.SSHPublicKey, input.SSHCIDR = "", ""
	draft, err := f.h.service.DraftVPS(ctx, "ws", input, actor)
	if err != nil {
		t.Fatal(err)
	}
	if publicVPS(draft)["needsDevice"] != true || draft.MonthlyCents != 0 {
		t.Fatal("unpaired draft was priced")
	}
	if _, err := f.store.ApproveVPS(ctx, "ws", draft.ID, draft.Digest, actor); !errors.Is(err, ErrConflict) {
		t.Fatalf("unpaired approval: %v", err)
	}
	read := func() map[string]any {
		req := httptest.NewRequest("GET", "/v1/cli/vps/"+draft.ID, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.RemoteAddr = "192.0.2.20:4567"
		req.Header.Set("X-Forwarded-For", "192.0.2.44")
		out := httptest.NewRecorder()
		f.h.ServeHTTP(out, req)
		requireStatus(t, out, 200)
		var data map[string]any
		if err := json.Unmarshal(out.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		if data["source"] != "192.0.2.20" || data["workspaceId"] != "ws" || data["id"] != draft.ID || data["plan"] != nil {
			t.Fatal("unexpected connection information")
		}
		return data
	}
	if read()["publicKey"] != "" {
		t.Fatal("unexpected initial key")
	}
	base := "/v1/workspaces/ws/vps/" + draft.ID
	body := map[string]string{"publicKey": key, "digest": draft.Digest, "source": "192.0.2.20"}
	for _, action := range []string{"/pair", "/approve", "/delete"} {
		requireStatus(t, requestJSONWithBearer(t, f.h, base+action, body, token), 403)
	}
	bad := map[string]string{"publicKey": key, "digest": draft.Digest, "source": "0.0.0.0/0"}
	requireStatus(t, requestJSON(t, f.h, "POST", base+"/pair", bad, f.cookie), 409)
	requireStatus(t, requestJSON(t, f.h, "POST", base+"/pair", body, f.cookie), 200)
	requireStatus(t, requestJSON(t, f.h, "POST", base+"/pair", body, f.cookie), 409)
	paired, err := f.store.VPS(ctx, "ws", draft.ID)
	if err != nil || paired.Request.SSHCIDR != "192.0.2.20/32" || paired.MonthlyCents == 0 || paired.Digest == draft.Digest || engine.applied != 0 {
		t.Fatalf("pairing did not produce an unapproved quote: %v", err)
	}
	if _, err := f.store.ApproveVPS(ctx, "ws", draft.ID, draft.Digest, actor); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale approval: %v", err)
	}
	if data := read(); data["publicKey"] != key || data["address"] != nil || data["hostFingerprint"] != nil {
		t.Fatal("connection data invalid before approval")
	}
	if _, err := f.store.pool.Exec(ctx, `INSERT INTO workspace_usage_caps(workspace_id,limit_cents) VALUES('ws',10000) ON CONFLICT(workspace_id) DO UPDATE SET limit_cents=10000`); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, requestJSON(t, f.h, "POST", base+"/approve", map[string]string{"digest": paired.Digest}, f.cookie), 202)
	if err := (&VPSDispatcher{Store: f.store, Engine: engine}).Reconcile(ctx, "ws", draft.ID); err != nil {
		t.Fatal(err)
	}
	if data := read(); data["phase"] != "ready" || data["hostFingerprint"] != "SHA256:test-host-key" || data["address"] != "192.0.2.10" || engine.applied != 1 {
		t.Fatal("approved machine not available")
	}
}
