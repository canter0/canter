package controlplane

import "time"

// AgentPresence is the human-truthful presence projection of an installation.
// Presence is derived from durable credential use; it never implies that Canter
// can wake or contact the agent. Until standby agents exist, every external
// installation is a live-session connection: the agent acts only while its own
// session chooses to use its credentials.
type AgentPresence struct {
	Mode       string `json:"mode"`
	State      string `json:"state"`
	NextAction string `json:"nextAction,omitempty"`
}

// presenceActiveWindow bounds how recently an installation must have used its
// credentials to count as active. It describes observed use only; an idle agent
// still holds valid credentials and may resume on its own.
const presenceActiveWindow = 15 * time.Minute

const (
	PresenceStateActive  = "active"
	PresenceStateIdle    = "idle"
	PresenceStateNotSeen = "not-seen"
	PresenceStateEnded   = "ended"
)

// deriveAgentPresence classifies one installation from its durable access and
// credential-use state. It deliberately reports observation, never reachability:
// "active" means the agent used its credentials inside the window, not that it
// is listening right now, and no live-session state means Canter can wake it.
func deriveAgentPresence(installation Installation, now time.Time) AgentPresence {
	presence := AgentPresence{Mode: "live"}
	ended := installation.RevokedAt != nil || (installation.ExpiresAt != nil && !installation.ExpiresAt.After(now))
	switch {
	case ended:
		presence.State = PresenceStateEnded
		presence.NextAction = "reconnect"
	case installation.LastSeenAt == nil:
		presence.State = PresenceStateNotSeen
		presence.NextAction = "resume-in-agent"
	case installation.LastSeenAt.After(now.Add(-presenceActiveWindow)):
		presence.State = PresenceStateActive
	default:
		presence.State = PresenceStateIdle
		presence.NextAction = "resume-in-agent"
	}
	return presence
}
