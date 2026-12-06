package remote

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"time"
)

// StandbyAgent is one owner's pre-installed agent CLI inside a free sandbox.
// The control plane never returns setup code or token hashes here.
type StandbyAgent struct {
	ID             string     `json:"id"`
	WorkspaceID    string     `json:"workspaceId"`
	OwnerAccountID string     `json:"ownerAccountId"`
	Provider       string     `json:"provider"`
	Name           string     `json:"name"`
	SandboxID      string     `json:"sandboxId,omitempty"`
	Status         string     `json:"status"`
	StatusDetail   string     `json:"statusDetail,omitempty"`
	VerifiedAt     *time.Time `json:"verifiedAt,omitempty"`
	LastUsedAt     *time.Time `json:"lastUsedAt,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}

// StandbyExchangeResult pairs the issued bearer setup token with the agent it
// manages. The token lives only for this setup session.
type StandbyExchangeResult struct {
	SetupToken string       `json:"setupToken"`
	Agent      StandbyAgent `json:"agent"`
}

// StandbyStatus is the CLI's progress view while the sandbox boots and the
// agent CLI installs.
type StandbyStatus struct {
	Agent        StandbyAgent `json:"agent"`
	SandboxPhase string       `json:"sandboxPhase"`
}

// StandbyCreateResult is the human-code response returned once to whoever
// created the standby agent in the workspace.
type StandbyCreateResult struct {
	Agent     StandbyAgent `json:"agent"`
	SetupCode string       `json:"setupCode"`
	ExpiresAt time.Time    `json:"expiresAt"`
}

// CreateStandbyAgent asks the control plane for a fresh one-time setup code.
// It authenticates with a personal API key (CANTER_API_KEY) like Me.
func (c *Client) CreateStandbyAgent(ctx context.Context, apiKey, workspaceID, provider, name string) (StandbyCreateResult, error) {
	var result StandbyCreateResult
	err := c.do(ctx, http.MethodPost, "/v1/workspaces/"+workspaceID+"/standby-agents", apiKey, map[string]string{"provider": provider, "name": name}, &result)
	return result, err
}

// StandbyExchange burns the one-time human code into a short-lived setup
// token and starts sandbox provisioning server-side.
func (c *Client) StandbyExchange(ctx context.Context, code string) (StandbyExchangeResult, error) {
	var result StandbyExchangeResult
	err := c.do(ctx, http.MethodPost, "/v1/standby-setups/exchange", "", map[string]string{"code": code}, &result)
	return result, err
}

// StandbyStatus polls boot/install progress for the bound setup token.
func (c *Client) StandbyStatus(ctx context.Context, token, id string) (StandbyStatus, error) {
	var result StandbyStatus
	err := c.do(ctx, http.MethodGet, "/v1/standby-setups/"+id, token, nil, &result)
	return result, err
}

// StandbyTerminalOpen starts a guest PTY for the interactive CLI sign-in.
func (c *Client) StandbyTerminalOpen(ctx context.Context, token, id string) (string, error) {
	var result struct {
		ID string `json:"id"`
	}
	err := c.do(ctx, http.MethodPost, "/v1/standby-setups/"+id+"/terminal", token, map[string]any{}, &result)
	return result.ID, err
}

// StandbyTerminalInput writes raw bytes to the guest PTY.
func (c *Client) StandbyTerminalInput(ctx context.Context, token, id, terminalID string, data []byte) error {
	return c.do(ctx, http.MethodPost, "/v1/standby-setups/"+id+"/terminal/"+terminalID+"/input", token, map[string]string{"d": base64.StdEncoding.EncodeToString(data)}, nil)
}

// StandbyTerminalResize reports the local terminal size to the guest PTY.
func (c *Client) StandbyTerminalResize(ctx context.Context, token, id, terminalID string, cols, rows int) error {
	return c.do(ctx, http.MethodPost, "/v1/standby-setups/"+id+"/terminal/"+terminalID+"/resize", token, map[string]int{"cols": cols, "rows": rows}, nil)
}

// StandbyTerminalClose ends the guest PTY session.
func (c *Client) StandbyTerminalClose(ctx context.Context, token, id, terminalID string) error {
	return c.do(ctx, http.MethodDelete, "/v1/standby-setups/"+id+"/terminal/"+terminalID, token, nil, nil)
}

// StandbyTerminalOutput opens the NDJSON output stream. The caller owns the
// returned body and must close it; the stream sends {"d":"<base64>"} chunks
// and ends with {"exit":true}. Use a client without a request timeout.
func (c *Client) StandbyTerminalOutput(ctx context.Context, token, id, terminalID string) (io.ReadCloser, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/standby-setups/"+id+"/terminal/"+terminalID+"/output", nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/x-ndjson")
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := c.http.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		defer response.Body.Close()
		raw, readErr := readResponse(response.Body)
		if readErr != nil {
			return nil, readErr
		}
		return nil, decodeResponse(response.StatusCode, raw, nil)
	}
	return response.Body, nil
}

// StandbyFinish verifies the CLI sign-in inside the guest and, on success,
// checkpoints it back to sleep.
func (c *Client) StandbyFinish(ctx context.Context, token, id string) (bool, StandbyAgent, error) {
	var result struct {
		Verified bool         `json:"verified"`
		Agent    StandbyAgent `json:"agent"`
	}
	err := c.do(ctx, http.MethodPost, "/v1/standby-setups/"+id+"/finish", token, map[string]any{}, &result)
	return result.Verified, result.Agent, err
}

// StandbyDiscard abandons the setup and deletes its sandbox.
func (c *Client) StandbyDiscard(ctx context.Context, token, id string) error {
	return c.do(ctx, http.MethodDelete, "/v1/standby-setups/"+id, token, nil, nil)
}
