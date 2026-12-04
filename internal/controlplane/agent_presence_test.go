package controlplane

import (
	"testing"
	"time"
)

func presenceFixture() Installation {
	return Installation{ID: "inst_test", WorkspaceID: "ws_test", Name: "Test agent", Harness: "codex"}
}

func TestDeriveAgentPresenceReportsObservationNotReachability(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

	notSeen := deriveAgentPresence(presenceFixture(), now)
	if notSeen.Mode != "live" || notSeen.State != PresenceStateNotSeen || notSeen.NextAction != "resume-in-agent" {
		t.Fatalf("never-seen installation: %+v", notSeen)
	}

	recent := now.Add(-presenceActiveWindow + time.Minute)
	active := deriveAgentPresence(func() Installation { i := presenceFixture(); i.LastSeenAt = &recent; return i }(), now)
	if active.State != PresenceStateActive || active.NextAction != "" {
		t.Fatalf("recently used installation: %+v", active)
	}

	stale := now.Add(-presenceActiveWindow - time.Minute)
	idle := deriveAgentPresence(func() Installation { i := presenceFixture(); i.LastSeenAt = &stale; return i }(), now)
	if idle.State != PresenceStateIdle || idle.NextAction != "resume-in-agent" {
		t.Fatalf("idle installation: %+v", idle)
	}

	revoked := now.Add(-time.Hour)
	ended := deriveAgentPresence(func() Installation { i := presenceFixture(); i.LastSeenAt = &recent; i.RevokedAt = &revoked; return i }(), now)
	if ended.State != PresenceStateEnded || ended.NextAction != "reconnect" {
		t.Fatalf("revoked installation: %+v", ended)
	}

	expiry := now.Add(-time.Minute)
	expired := deriveAgentPresence(func() Installation { i := presenceFixture(); i.ExpiresAt = &expiry; return i }(), now)
	if expired.State != PresenceStateEnded {
		t.Fatalf("expired installation: %+v", expired)
	}

	futureExpiry := now.Add(time.Hour)
	temporary := deriveAgentPresence(func() Installation { i := presenceFixture(); i.LastSeenAt = &recent; i.ExpiresAt = &futureExpiry; return i }(), now)
	if temporary.State != PresenceStateActive {
		t.Fatalf("unexpired temporary installation must not count as ended: %+v", temporary)
	}
}
