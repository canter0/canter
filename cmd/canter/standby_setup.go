package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/canter0/canter/sdk/remote"
)

const standbySetupUsage = `usage: canter agent setup [claude] [--code XXXX-XXXX] [--api-url URL]

Install Claude Code inside a private 1 GiB Canter sandbox, sign in once in
this terminal, then freeze the VM so it costs $0 while asleep. Canter wakes
it whenever the agent is needed.`

func agentSetupCommand(args []string) error {
	// The printed onboarding command is `canter agent setup claude --code X`:
	// stdlib flag parsing stops at the leading positional, so lift it out first.
	provider := "claude"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		provider = strings.ToLower(args[0])
		args = args[1:]
	}
	fs := flag.NewFlagSet("agent setup", flag.ContinueOnError)
	apiURL := fs.String("api-url", defaultAPIURL(), "Canter control-plane URL")
	code := fs.String("code", "", "one-time setup code from Canter (XXXX-XXXX)")
	name := fs.String("name", "Claude Code", "standby agent display name")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if provider != "claude" {
		return errors.New("only the claude standby provider is supported right now")
	}
	client, err := remote.New(*apiURL, nil)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	keys := make(chan []byte, 32)
	go pumpStdin(keys)

	setupCode := strings.ToUpper(strings.TrimSpace(*code))
	if setupCode == "" {
		created, err := createStandbyWithAPIKey(ctx, client, provider, *name)
		if err != nil {
			return err
		}
		setupCode = created.SetupCode
		fmt.Printf("Setup code %s (valid for 10 minutes).\n", created.SetupCode)
	}
	setup, err := client.StandbyExchange(ctx, setupCode)
	if err != nil {
		return err
	}
	agent := setup.Agent
	token := setup.SetupToken

	fmt.Println("Creating 1 GiB free sandbox…")
	shown := ""
	for {
		status, err := client.StandbyStatus(ctx, token, agent.ID)
		if err != nil {
			return err
		}
		agent = status.Agent
		line := standbyStatusLine(agent.Status, status.SandboxPhase)
		if line != "" && line != shown {
			shown = line
			fmt.Println(line)
		}
		switch agent.Status {
		case "awaiting_login":
			goto ready
		case "failed":
			return fmt.Errorf("setup failed: %s", fallback(agent.StatusDetail, "unknown error"))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}

ready:
	// Keys pressed while the sandbox booted must not type themselves into the
	// login session: drain anything buffered before the first PTY opens.
drain:
	for {
		select {
		case _, open := <-keys:
			if !open {
				break drain
			}
		default:
			break drain
		}
	}
	for {
		if err := standbyLoginSession(ctx, client, *apiURL, token, agent.ID, keys); err != nil {
			return err
		}
		fmt.Println("\nSession ended. Verifying Claude Code sign-in and freezing your sandbox…")
		verifyCtx, verifyCancel := context.WithTimeout(ctx, 90*time.Second)
		verified, agent, err := client.StandbyFinish(verifyCtx, token, agent.ID)
		verifyCancel()
		if err != nil {
			return err
		}
		if verified {
			return standbyWaitFrozen(ctx, client, token, agent.ID)
		}
		fmt.Println("\nSign-in wasn't completed yet.")
		fmt.Print("[r] Reconnect / [d] Discard sandbox: ")
		choice := readChoice(keys)
		if choice == 'd' || choice == 'D' {
			if err := client.StandbyDiscard(ctx, token, agent.ID); err != nil {
				return err
			}
			fmt.Println("Sandbox discarded.")
			return nil
		}
		if choice != 'r' && choice != 'R' && choice != '\n' {
			fmt.Println("Discarding nothing; run canter agent setup again with a fresh code.")
			return nil
		}
	}
}

// createStandbyWithAPIKey drives the --code-free path: the personal API key
// picks the account's first workspace and mints the one-time setup code.
func createStandbyWithAPIKey(ctx context.Context, client *remote.Client, provider, name string) (remote.StandbyCreateResult, error) {
	apiKey := strings.TrimSpace(os.Getenv("CANTER_API_KEY"))
	if apiKey == "" {
		return remote.StandbyCreateResult{}, errors.New("agent setup requires --code or CANTER_API_KEY in the environment")
	}
	callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	me, err := client.Me(callCtx, apiKey)
	if err != nil {
		return remote.StandbyCreateResult{}, err
	}
	if len(me.Workspaces) == 0 {
		return remote.StandbyCreateResult{}, errors.New("this account has no workspace yet — create one in Canter first")
	}
	return client.CreateStandbyAgent(callCtx, apiKey, me.Workspaces[0].ID, provider, name)
}

// makeRawTerminal switches the local TTY to raw mode for the PTY bridge; it
// returns nil (and no error) when stdin is not a terminal.
func makeRawTerminal() (*term.State, error) {
	if !term.IsTerminal(os.Stdin.Fd()) {
		return nil, nil
	}
	return term.MakeRaw(os.Stdin.Fd())
}

func restoreTerminal(state *term.State) {
	_ = term.Restore(os.Stdin.Fd(), state)
}

// sendInitialSize reports the local window size to the guest PTY; it is also
// the SIGWINCH handler.
func sendInitialSize(stream *remote.Client, token, agentID, terminalID string) {
	cols, rows, err := term.GetSize(os.Stdin.Fd())
	if err != nil || cols <= 0 || rows <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = stream.StandbyTerminalResize(ctx, token, agentID, terminalID, cols, rows)
}

// pumpStdin is the single stdin reader for the whole command; terminal
// sessions and later prompts share it so no reader is leaked per session.
func pumpStdin(keys chan<- []byte) {
	buffer := make([]byte, 512)
	for {
		n, err := os.Stdin.Read(buffer)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buffer[:n])
			keys <- chunk
		}
		if err != nil {
			close(keys)
			return
		}
	}
}

func standbyStatusLine(status, phase string) string {
	switch status {
	case "provisioning":
		return "Booting sandbox VM…"
	case "installing":
		return "Installing Claude Code…"
	case "verifying":
		return "Verifying sign-in…"
	case "freezing":
		return "Saving encrypted snapshot & shutting down VM…"
	case "frozen":
		return ""
	case "awaiting_login":
		return ""
	}
	if phase == "queued" || phase == "provisioning" {
		return "Booting sandbox VM…"
	}
	return ""
}

// standbyLoginSession opens the guest PTY and bridges it to this terminal
// until the remote session exits.
func standbyLoginSession(ctx context.Context, rpc *remote.Client, apiURL, token, agentID string, keys <-chan []byte) error {
	openCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	terminalID, err := rpc.StandbyTerminalOpen(openCtx, token, agentID)
	cancel()
	if err != nil {
		return err
	}
	// The NDJSON output stream is long-lived; use a client with no timeout.
	stream, err := remote.New(apiURL, &http.Client{Timeout: 0})
	if err != nil {
		return err
	}
	sessionCtx, endSession := context.WithCancel(ctx)
	defer endSession()

	raw, rawErr := makeRawTerminal()
	if rawErr == nil && raw != nil {
		defer restoreTerminal(raw)
	}
	sendInitialSize(stream, token, agentID, terminalID)
	resizes := watchResize()
	go func() {
		for range resizes {
			sendInitialSize(stream, token, agentID, terminalID)
		}
	}()

	outputDone := make(chan error, 1)
	go func() {
		outputDone <- relayTerminalOutput(sessionCtx, stream, token, agentID, terminalID)
	}()

	// Once the stream is up, drop straight into the login helper so the PTY
	// closes itself the moment the human exits claude.
	go func() {
		timer := time.NewTimer(300 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-sessionCtx.Done():
		case <-timer.C:
			inputCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			_ = stream.StandbyTerminalInput(inputCtx, token, agentID, terminalID, []byte("exec \"$HOME/.local/bin/canter-claude-login\"\n"))
			cancel()
		}
	}()

	var pending []byte
	flush := time.NewTicker(20 * time.Millisecond)
	defer flush.Stop()
	for {
		select {
		case err := <-outputDone:
			endSession()
			return err
		case chunk, ok := <-keys:
			if !ok {
				return nil
			}
			pending = append(pending, chunk...)
		case <-flush.C:
			if len(pending) > 0 {
				data := pending
				pending = nil
				inputCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
				_ = stream.StandbyTerminalInput(inputCtx, token, agentID, terminalID, data)
				cancel()
			}
		case <-sessionCtx.Done():
			return nil
		}
	}
}

// relayTerminalOutput decodes NDJSON {"d": base64} chunks to stdout until the
// server reports {"exit":true} or the stream dies.
func relayTerminalOutput(ctx context.Context, stream *remote.Client, token, agentID, terminalID string) error {
	body, err := stream.StandbyTerminalOutput(ctx, token, agentID, terminalID)
	if err != nil {
		return err
	}
	defer body.Close()
	reader := bufio.NewReader(body)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			var event struct {
				D    string `json:"d"`
				Exit bool   `json:"exit"`
			}
			if json.Unmarshal(line, &event) == nil {
				if event.Exit {
					return nil
				}
				if event.D != "" {
					data, decodeErr := base64.StdEncoding.DecodeString(event.D)
					if decodeErr == nil {
						_, _ = os.Stdout.Write(data)
					}
				}
			}
		}
		if err != nil {
			return err
		}
	}
}

// standbyWaitFrozen polls until the verified sandbox finishes checkpointing.
func standbyWaitFrozen(ctx context.Context, client *remote.Client, token, agentID string) error {
	shownFreeze := false
	for {
		status, err := client.StandbyStatus(ctx, token, agentID)
		if err != nil {
			return err
		}
		switch status.Agent.Status {
		case "frozen":
			fmt.Println("\nAll set! Claude Code is frozen and ready ($0 while asleep). Canter will wake it whenever you need it.")
			return nil
		case "failed":
			return fmt.Errorf("freeze failed: %s", fallback(status.Agent.StatusDetail, "unknown error"))
		default:
			if !shownFreeze {
				shownFreeze = true
				fmt.Println("Saving encrypted snapshot & shutting down VM…")
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

// readChoice consumes the stdin pump until a meaningful answer arrives.
func readChoice(keys <-chan []byte) byte {
	for chunk := range keys {
		for _, b := range chunk {
			switch b {
			case 'r', 'R', 'd', 'D':
				return b
			}
		}
	}
	return 0
}

func fallback(value, alt string) string {
	if strings.TrimSpace(value) == "" {
		return alt
	}
	return value
}
