package controlplane

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/canter0/canter/sdk"
)

func TestVPSRegionCatalog(t *testing.T) {
	for _, value := range []string{
		"us-east-1", "us-east-1=", "private=abc", "us-unknown-1=one",
		"us-east-1=one,us-east-1=two", "us-east-1=one,nl-west-1=one",
		"us-west-1=https://other", "us-west-1=a,", "us-west-1=../other",
	} {
		if _, err := ParseVPSRegions(value, ""); err == nil {
			t.Errorf("accepted %q", value)
		}
	}
	for raw, code := range map[string]string{"eu-west1": "nl-west-1", "us-east2": "us-central-1", "unlisted": ""} {
		regions, err := ParseVPSRegions("", raw)
		if err != nil {
			t.Fatal(err)
		}
		service := Service{VPSRegions: regions}
		r, err := service.vpsLocation("")
		if err != nil || r.Code != code || (code != "" && r.target != raw) {
			t.Fatalf("unexpected region for %q: %+v %v", raw, r, err)
		}
		if _, err := service.vpsLocation("zz-west-1"); err == nil {
			t.Fatal("unknown region accepted")
		}
	}
}

func TestVPSRegionBoundAtDraft(t *testing.T) {
	f := cliAuthTestFixture(t, nil)
	service := f.h.service
	service.Engine = &vpsFakeEngine{}
	regions, err := ParseVPSRegions("us-central-1=private-one,nl-west-1=private-two", "")
	if err != nil {
		t.Fatal(err)
	}
	service.VPSRegions = regions
	const base = "/v1/workspaces/ws/vps"
	list := requestJSON(t, f.h, http.MethodGet, base, nil, f.cookie)
	requireStatus(t, list, http.StatusOK)
	if strings.Contains(list.Body.String(), "private-") || !strings.Contains(list.Body.String(), `"regions":["us-central-1","nl-west-1"]`) {
		t.Fatalf("unexpected public region listing: %s", list.Body)
	}
	body := map[string]any{"name": "docs", "vcpus": 2, "memoryMiB": 4096, "diskGiB": 40, "region": "private-two"}
	requireStatus(t, requestJSON(t, f.h, http.MethodPost, base, body, f.cookie), http.StatusConflict)
	body["region"] = "nl-west-1"
	body["computeRegion"] = "private-one"
	requireStatus(t, requestJSON(t, f.h, http.MethodPost, base, body, f.cookie), http.StatusBadRequest)
	delete(body, "computeRegion")
	result := requestJSON(t, f.h, http.MethodPost, base, body, f.cookie)
	requireStatus(t, result, http.StatusCreated)
	var draft struct {
		ID, Region, Digest string
		NeedsDevice        bool
	}
	if err := json.Unmarshal(result.Body.Bytes(), &draft); err != nil || draft.Region != "nl-west-1" || !draft.NeedsDevice || strings.Contains(result.Body.String(), "private-") {
		t.Fatalf("unexpected public draft: %s", result.Body)
	}
	operator := &OperatorRuntime{Server: f.h}
	catalog, handled, err := operator.localTool(context.Background(), OperatorRun{}, Conversation{WorkspaceID: "ws", AccountID: "owner"}, Principal{}, "canter_list_vps", nil)
	if err != nil || !handled {
		t.Fatalf("list VPS catalog: %v", err)
	}
	public, err := json.Marshal(catalog)
	if err != nil || !strings.Contains(string(public), `"name":"Medium"`) || !strings.Contains(string(public), `"regions":["us-central-1","nl-west-1"]`) || strings.Contains(string(public), "private-") {
		t.Fatal("Chat did not receive public VPS sizes and regions")
	}
	// A changed mapping after draft creation must not send the VM elsewhere.
	service.VPSRegions[1].target = "private-new"
	ctx := context.Background()
	paired, err := service.pairVPS(ctx, "ws", draft.ID, draft.Digest, vpsTestRequest(t).SSHPublicKey, "192.0.2.40", sdk.ActorRef{Kind: "human", ID: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	if paired.Plan.ComputeRegion != "private-two" || publicVPS(paired)["sshPublicKey"] != nil || publicVPS(paired)["region"] != draft.Region || paired.Digest == draft.Digest {
		t.Fatal("region lost during pairing")
	}
	persisted, err := f.store.VPS(ctx, "ws", draft.ID)
	if err != nil || persisted.Plan.ComputeRegion != "private-two" || vpsDigest(persisted) != paired.Digest {
		t.Fatalf("regional plan did not round trip: %v", err)
	}
	persisted.Plan.ComputeRegion = "private-new"
	if vpsDigest(persisted) == paired.Digest {
		t.Fatal("changing the private region did not invalidate approval")
	}
	paired.Region = "us-central-1"
	if vpsDigest(paired) == paired.Digest {
		t.Fatal("changing the public region did not invalidate approval")
	}
}
