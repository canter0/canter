package controlplane

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/canter0/canter/internal/wrencomputer"
)

func shortJobFixture(t *testing.T, id string, stdout []byte) wrencomputer.Job {
	t.Helper()
	exit := 0
	out := wrencomputer.JobLogChunk{JobID: id, Stream: "stdout", Status: "completed", Data: stdout, NextOffset: int64(len(stdout)), EOF: true, ExitCode: &exit}
	errOut := out
	errOut.Stream, errOut.Data, errOut.NextOffset = "stderr", []byte{}, 0
	raw, err := json.Marshal([]wrencomputer.JobLogChunk{out, errOut})
	if err != nil {
		t.Fatal(err)
	}
	return wrencomputer.Job{ID: id, Status: out.Status, ExitCode: &exit, InitialOutput: raw}
}

func TestSandboxInitialOutputValidation(t *testing.T) {
	job := shortJobFixture(t, "job_short", []byte("ok"))
	pair := sandboxInitialOutput(job)
	if len(pair) != 2 || string(pair[0].Data) != "ok" || pair[1].Data == nil || len(pair[1].Data) != 0 {
		t.Fatal("complete pair rejected")
	}
	for _, change := range []struct{ from, to string }{
		{`"job_short"`, `"other"`}, {`"stdout"`, `"stderr"`}, {`"completed"`, `"running"`},
		{`"offset":0`, `"offset":1`}, {`"offset":0,`, ``}, {`"nextOffset":2`, `"nextOffset":1`},
		{`"eof":true`, `"eof":false`}, {`"logTruncated":false`, `"logTruncated":true`},
		{`"logTruncated":false`, `"logTruncated":null`}, {`"exitCode":0`, `"exitCode":7`},
		{`"exitCode":0`, `"exitCode":null`}, {`"dataBase64":""`, `"dataBase64":null`},
		{`"dataBase64":"b2s="`, `"dataBase64":"not base64"`},
	} {
		bad := job
		bad.InitialOutput = bytes.Replace(job.InitialOutput, []byte(change.from), []byte(change.to), 1)
		if sandboxInitialOutput(bad) != nil {
			t.Errorf("accepted malformed pair: %q -> %q", change.from, change.to)
		}
	}
	for _, raw := range []string{`[`, `[]`, `[{}]`, `null`} {
		job.InitialOutput = json.RawMessage(raw)
		if sandboxInitialOutput(job) != nil {
			t.Errorf("accepted %q", raw)
		}
	}
	for _, size := range []int{16384, 16385} {
		if (sandboxInitialOutput(shortJobFixture(t, "job_size", make([]byte, size))) != nil) != (size == 16384) {
			t.Errorf("wrong decision for %d bytes", size)
		}
	}
}

func TestSandboxInitialOutputHTTP(t *testing.T) {
	f := cliSandboxFixture(t)
	v := f.ready(t, f.create(t, "inline", "free-1x1", http.StatusAccepted))
	key := createTestAPIKey(t, f.h, f.s, f.cookie.Value, "inline", 1)
	path := "/v1/workspaces/" + v.WorkspaceID + "/sandboxes/" + v.ID + "/jobs"
	client := &sandboxFakeClient{capabilities: wrencomputer.Capabilities{WorkflowProtocol: 1}}
	f.h.sandboxDial = func(wrencomputer.Config) (sandboxAgentClient, error) { return client, nil }
	for _, tc := range []struct {
		name           string
		prefer, inline bool
	}{
		{"default", false, false}, {"requested", true, true}, {"legacy", true, false},
		{"running", true, false}, {"oversized", true, false}, {"keyed", true, false}, {"revoked", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			launches := 0
			client.startHook = func(ctx context.Context, r wrencomputer.JobRequest) (wrencomputer.Job, error) {
				launches++
				if r.PreferInitialOutput != tc.prefer {
					t.Errorf("unexpected guest preference: %t", r.PreferInitialOutput)
				}
				j := shortJobFixture(t, r.ID, []byte("ok"))
				j.Output = "private combined log"
				switch tc.name {
				case "legacy":
					j.InitialOutput = nil
				case "running":
					j.Status, j.ExitCode = "running", nil
				case "oversized":
					j = shortJobFixture(t, r.ID, make([]byte, 16385))
				case "revoked":
					if err := f.s.RevokePersonalAPIKey(ctx, f.account.ID, key.Key.ID); err != nil {
						t.Fatal(err)
					}
				}
				return j, nil
			}
			req := httptest.NewRequest("POST", path, strings.NewReader(`{"command":"printf ok","secretRefs":{}}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+key.Secret)
			if tc.prefer {
				req.Header.Set("Prefer", "return=representation")
			}
			if tc.name == "keyed" {
				req.Header.Set("Idempotency-Key", "queue-must-not-inline")
			}
			res := httptest.NewRecorder()
			f.h.ServeHTTP(res, req)
			requireStatus(t, res, 202)
			var receipt struct {
				JobID         string
				Status        string
				InitialOutput []wrencomputer.JobLogChunk
			}
			if err := json.Unmarshal(res.Body.Bytes(), &receipt); err != nil || receipt.JobID == "" ||
				strings.Contains(res.Body.String(), "private combined log") {
				t.Fatalf("invalid start receipt: %s", res.Body)
			}
			if tc.name == "keyed" {
				if launches != 0 || receipt.Status != "queued" {
					t.Fatal("keyed job bypassed durable queue")
				}
			} else if launches != 1 {
				t.Fatalf("launches=%d", launches)
			}
			if tc.inline {
				if len(receipt.InitialOutput) != 2 || string(receipt.InitialOutput[0].Data) != "ok" ||
					receipt.InitialOutput[1].Data == nil || res.Header().Get("Preference-Applied") != "return=representation" ||
					!strings.Contains(res.Header().Get("Cache-Control"), "no-store") {
					t.Fatalf("missing output or cache controls: %s", res.Body)
				}
			} else if strings.Contains(res.Body.String(), "initialOutput") || res.Header().Get("Preference-Applied") != "" {
				t.Fatal("unexpected inline output")
			}
		})
	}
}
