package sdk

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/canter0/canter/internal/provider/compute"
	"golang.org/x/crypto/ssh"
)

// VPSPlan is private control-plane evidence. Provider identifiers and bootstrap
// scripts are never included in the public proposal or model observations.
type VPSPlan struct {
	Spec     Spec          `json:"spec"`
	Shape    compute.Shape `json:"shape"`
	ImageID  string        `json:"imageId"`
	Networks []string      `json:"networks"`
}

type VPSRequest struct {
	Name         string `json:"name"`
	VCPUs        int    `json:"vcpus"`
	MemoryMiB    int    `json:"memoryMiB"`
	DiskGiB      int    `json:"diskGiB"`
	SSHPublicKey string `json:"sshPublicKey"`
	SSHCIDR      string `json:"sshCidr"`
	ForSeconds   int    `json:"forSeconds"`
	// ImageID pins a specific provider image instead of the default alias.
	ImageID string `json:"imageId,omitempty"`
}

func (r *VPSRequest) Validate() error {
	if !safeName.MatchString(r.Name) {
		return fmt.Errorf("server name must start with a letter and contain up to 48 lowercase letters, numbers, or hyphens")
	}
	if r.VCPUs < 1 || r.VCPUs > 32 || r.MemoryMiB < 512 || r.MemoryMiB > 131072 || r.DiskGiB < 10 || r.DiskGiB > 2048 {
		return fmt.Errorf("requested VM dimensions are outside supported bounds")
	}
	if r.ForSeconds != 0 && (r.ForSeconds < 300 || r.ForSeconds > 604800) {
		return fmt.Errorf("temporary servers require a duration from 5 minutes to 7 days; use 0 for no automatic expiry")
	}
	key, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(r.SSHPublicKey))
	if err != nil || len(rest) != 0 || len(options) != 0 || len(r.SSHPublicKey) > 16384 {
		return fmt.Errorf("supply one SSH public key without authorized_keys options; never a private key")
	}
	r.SSHPublicKey = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	cidr, err := netip.ParsePrefix(r.SSHCIDR)
	if err != nil || !cidr.Addr().Is4() {
		return fmt.Errorf("SSH access needs an IPv4 CIDR, for example your public IP followed by /32")
	}
	r.SSHCIDR = cidr.Masked().String()
	return nil
}

func (c *Client) PlanVPS(ctx context.Context, workspace, id string, request VPSRequest) (VPSPlan, error) {
	if err := request.Validate(); err != nil {
		return VPSPlan{}, err
	}
	if !safeM1Segment.MatchString(workspace) || !safeM1Segment.MatchString(id) {
		return VPSPlan{}, fmt.Errorf("invalid VPS ownership namespace")
	}
	resolver, ok := c.compute.(interface {
		ResolveSize(context.Context, int, int, int, string) (compute.Shape, string, []string, error)
	})
	if !ok {
		return VPSPlan{}, fmt.Errorf("VM catalog is unavailable")
	}
	shape, image, networks, err := resolver.ResolveSize(ctx, request.VCPUs, request.MemoryMiB, request.DiskGiB, "ubuntu-24.04")
	if err != nil {
		return VPSPlan{}, err
	}
	if request.ImageID != "" {
		validator, ok := c.compute.(interface {
			ResolveImageID(context.Context, string) error
		})
		if !ok {
			return VPSPlan{}, fmt.Errorf("pinned VM images are unavailable")
		}
		if err := validator.ResolveImageID(ctx, request.ImageID); err != nil {
			return VPSPlan{}, err
		}
		image = request.ImageID
	}
	identity := sha256.Sum256([]byte(workspace + "/" + id))
	imageLabel := "ubuntu-24.04"
	if request.ImageID != "" {
		imageLabel = request.ImageID
	}
	spec := Spec{APIVersion: APIVersion, Kind: "Sandbox", Metadata: Metadata{Name: "vps-" + hex.EncodeToString(identity[:16])}, Spec: Desired{Intent: "Standalone VPS " + request.Name, Compute: ComputeSpec{Class: "vps", Image: imageLabel, Replicas: 1, Bootstrap: vpsBootstrap(request)}, M1: M1Spec{Prefix: "workspaces/" + workspace + "/vps/" + id}, Policy: Policy{MaxReplicas: 1}}}
	return VPSPlan{Spec: spec, Shape: shape, ImageID: image, Networks: networks}, nil
}

func vpsBootstrap(request VPSRequest) string {
	key := base64.StdEncoding.EncodeToString([]byte(request.SSHPublicKey + "\n"))
	// Only validated public key/CIDR enter the fixed script. No user shell or
	// passwords are accepted. The guest firewall also restricts the provider's
	// TCP/22 rule to the source range approved by the human.
	return `export DEBIAN_FRONTEND=noninteractive
command -v ufw >/dev/null
command -v sshd >/dev/null
id canter >/dev/null 2>&1 || useradd -m -s /bin/bash canter
install -d -m 700 -o canter -g canter /home/canter/.ssh
printf '%s' '` + key + `' | base64 -d > /home/canter/.ssh/authorized_keys
chown canter:canter /home/canter/.ssh/authorized_keys
chmod 600 /home/canter/.ssh/authorized_keys
printf 'canter ALL=(ALL) NOPASSWD:ALL\n' > /etc/sudoers.d/canter
chmod 440 /etc/sudoers.d/canter
printf 'PasswordAuthentication no\nKbdInteractiveAuthentication no\nPermitRootLogin no\nAllowUsers canter\n' > /etc/ssh/sshd_config.d/00-canter.conf
ufw default deny incoming
ufw default allow outgoing
ufw allow from ` + request.SSHCIDR + ` to any port 22 proto tcp
ufw --force enable
sshd -t
systemctl restart ssh
systemctl is-active --quiet ssh
ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub -E sha256 | awk '{print $2}'`
}

// ApplyVPS reuses the fenced lifecycle without a second model-generated plan.
// Recovery cannot recreate a destroyed server or substitute another shape.
func (c *Client) ApplyVPS(ctx context.Context, plan VPSPlan) (State, error) {
	spec := plan.Spec
	if err := spec.Validate(); err != nil {
		return State{}, err
	}
	key := stateKey(spec)
	var state State
	found, etag, err := c.m1.GetJSONVersion(ctx, key, &state)
	if err != nil {
		return state, err
	}
	if !found {
		state, err = c.createResolvedIntent(ctx, spec, key, false, etag, plan.Shape, plan.ImageID, plan.Networks)
		if err != nil {
			return state, err
		}
	}
	if state.CreationIntent == nil || state.CreationIntent.ShapeID != plan.Shape.ID || state.CreationIntent.ImageID != plan.ImageID {
		return state, fmt.Errorf("VM state differs from the approved allocation")
	}
	if state.Phase == "creating" {
		if err = validateCreationIntent(spec, state); err != nil {
			return state, err
		}
		if err = c.reconcileCreation(ctx, spec, key, &state); err != nil {
			return state, err
		}
	}
	result := ApplyResult{State: state}
	if state.Phase == "escalated" {
		if err := c.recoverVPSSSHExposure(ctx, spec, &result); err != nil {
			return result.State, err
		}
		return result.State, nil
	}
	if state.Phase != "ready" {
		return state, fmt.Errorf("VM needs attention in phase %s", state.Phase)
	}
	sum := sha256.Sum256([]byte(spec.Spec.M1.Prefix))
	if err = c.exposeSpecTCP(ctx, spec, &result, false, 22, spec.Metadata.Name+"-ssh", fmt.Sprintf("sha256:%x", sum)); err != nil {
		var ambiguous *compute.AmbiguousManagedResourceError
		if errors.As(err, &ambiguous) && ambiguous.OwnedPolicy != nil && ambiguous.OwnedPolicy.ID != "" && ambiguous.OwnedPolicy.PortID != "" && ambiguous.OwnedPolicy.Port == 22 {
			if recoverErr := c.recoverVPSSSHExposure(ctx, spec, &result); recoverErr != nil {
				return result.State, recoverErr
			}
			return result.State, nil
		}
		return result.State, err
	}
	return result.State, nil
}

// recoverVPSSSHExposure resumes the same previously approved named and owned
// sandbox SSH policy after a provider response escalated it (policy and rule
// created, the attachment interrupted). It never allocates a new VM; the owned
// partial must be provably visible to lookup, then the existing fenced
// exposure path completes the same durable intent.
func (c *Client) recoverVPSSSHExposure(ctx context.Context, spec Spec, result *ApplyResult) error {
	state := result.State
	intent := state.ExposureIntent
	if state.CreationIntent == nil || state.CreationIntent.Phase != "ready" || state.Phase != "escalated" ||
		intent == nil || intent.Phase != "escalated" || !intent.MutationUnresolved ||
		len(state.Resources) != 1 || state.Resources[0].Status == "DELETED" {
		return fmt.Errorf("sandbox %q cannot recover its SSH endpoint from phase %s", spec.Metadata.Name, state.Phase)
	}
	name := spec.Metadata.Name + "-ssh"
	sum := sha256.Sum256([]byte(spec.Spec.M1.Prefix))
	ownership := fmt.Sprintf("sha256:%x", sum)
	if intent.ServerID != state.Resources[0].ID || intent.Name != name || intent.Ownership != ownership || intent.Protocol != "tcp" || intent.Port != 22 {
		return fmt.Errorf("sandbox %q escalated SSH endpoint does not match the approved policy", spec.Metadata.Name)
	}
	if err := validateCreationIntent(spec, state); err != nil {
		return err
	}
	request := compute.ManagedTCPExposureRequest{ServerID: intent.ServerID, Name: intent.Name, Ownership: intent.Ownership, Port: intent.Port}
	_, recovered, err := c.compute.FindManagedTCPExposure(ctx, request)
	if err != nil {
		var ambiguous *compute.AmbiguousManagedResourceError
		if !errors.As(err, &ambiguous) || ambiguous.OwnedPolicy == nil || ambiguous.OwnedPolicy.ID == "" || ambiguous.OwnedPolicy.PortID == "" || ambiguous.OwnedPolicy.Port != 22 {
			return err
		}
	} else if !recovered {
		return fmt.Errorf("sandbox %q SSH endpoint intent has no visible exact managed policy", spec.Metadata.Name)
	}
	return c.exposeSpecTCP(ctx, spec, result, true, 22, name, ownership)
}

func (c *Client) VPSHostFingerprint(ctx context.Context, plan VPSPlan) (string, error) {
	var state State
	if err := c.m1.Get(ctx, stateKey(plan.Spec), &state); err != nil {
		return "", err
	}
	address, err := vpsSSHProbeAddress(plan, state)
	if err != nil {
		return "", err
	}
	probe := c.sshHostKeyProbe
	if probe == nil {
		probe = probeSSHHostKey
	}
	fingerprint, err := probe(ctx, address)
	if err != nil {
		return "", fmt.Errorf("VM SSH host key probe failed: %w", err)
	}
	if fingerprint == "" {
		return "", fmt.Errorf("VM SSH host key probe returned no fingerprint")
	}
	return fingerprint, nil
}

// vpsSSHProbeAddress selects the provider-recorded IPv4 address for exactly
// the approved, ready server generation. Boot proofs are deliberately absent
// from this trust decision: they are guest-controlled compatibility signals.
func vpsSSHProbeAddress(plan VPSPlan, state State) (string, error) {
	generationErr := fmt.Errorf("VM state does not prove the approved server generation")
	if state.Sandbox != plan.Spec.Metadata.Name || state.Phase != "ready" || state.CreationIntent == nil || state.CreationIntent.Phase != "ready" {
		return "", generationErr
	}
	if state.CreationIntent.ShapeID != plan.Shape.ID || state.CreationIntent.ImageID != plan.ImageID || len(state.CreationIntent.Resources) != 1 || len(state.Resources) != 1 {
		return "", generationErr
	}
	intent := state.CreationIntent.Resources[0]
	resource := state.Resources[0]
	if intent.Phase != "ready" || intent.ResourceID == "" || intent.ResourceID != resource.ID || intent.Name != resource.Name {
		return "", generationErr
	}
	address, err := netip.ParseAddr(resource.Address)
	if err != nil || !address.Is4() {
		return "", fmt.Errorf("VM provider IPv4 address is unavailable for SSH host verification")
	}
	return address.String(), nil
}

var (
	errSSHHostKeyChanged     = errors.New("SSH host key changed during verification")
	errSSHHostKeyUnsupported = errors.New("SSH host key is not Ed25519")
	errSSHHostKeyUnavailable = errors.New("SSH host key probe did not complete before its deadline")
)

type sshHostKeyProbeBounds struct {
	total          time.Duration
	attempt        time.Duration
	initialBackoff time.Duration
	maxBackoff     time.Duration
	consistent     int
}

func defaultSSHHostKeyProbeBounds() sshHostKeyProbeBounds {
	return sshHostKeyProbeBounds{
		total:          45 * time.Second,
		attempt:        5 * time.Second,
		initialBackoff: 250 * time.Millisecond,
		maxBackoff:     2 * time.Second,
		consistent:     2,
	}
}

func probeSSHHostKey(ctx context.Context, address string) (string, error) {
	return probeSSHHostKeyPort(ctx, address, 22)
}

// probeSSHHostKeyPort independently observes the SSH host key presented by
// the allocated network address. Client authentication is expected to fail:
// the host key is part of the earlier transport handshake and is confirmed by
// a second matching probe. A changing key is ambiguous and fails closed rather
// than racing to trust the newest answer. Raw banners, disconnect text, and
// other host-controlled metadata are never returned.
func probeSSHHostKeyPort(ctx context.Context, address string, port int) (string, error) {
	return probeSSHHostKeyPortWithBounds(ctx, address, port, defaultSSHHostKeyProbeBounds())
}

func probeSSHHostKeyPortWithBounds(ctx context.Context, address string, port int, bounds sshHostKeyProbeBounds) (string, error) {
	if port < 1 || port > 65535 {
		return "", fmt.Errorf("SSH host key probe requires a valid TCP port")
	}
	if bounds.total <= 0 || bounds.attempt <= 0 || bounds.initialBackoff <= 0 || bounds.maxBackoff < bounds.initialBackoff || bounds.consistent < 1 {
		return "", fmt.Errorf("SSH host key probe bounds are invalid")
	}
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		return "", err
	}
	probeCtx, cancel := context.WithTimeout(ctx, bounds.total)
	defer cancel()
	var observed []byte
	fingerprint := ""
	consistent := 0
	backoff := bounds.initialBackoff
	for {
		if err := probeCtx.Err(); err != nil {
			return "", sshHostKeyProbeContextError(ctx, err)
		}
		attempt, attemptErr := probeSSHHostKeyOnce(probeCtx, address, port, signer, bounds.attempt)
		if err := probeCtx.Err(); err != nil {
			return "", sshHostKeyProbeContextError(ctx, err)
		}
		if terminal := terminalSSHHostKeyProbeError(attemptErr); terminal != nil {
			return "", terminal
		}
		if len(attempt.key) != 0 {
			if observed != nil && !bytes.Equal(observed, attempt.key) {
				return "", errSSHHostKeyChanged
			}
			if observed == nil {
				observed = append([]byte(nil), attempt.key...)
				fingerprint = attempt.fingerprint
			}
			if attempt.authComplete {
				consistent++
				if consistent >= bounds.consistent {
					return fingerprint, nil
				}
			}
		}
		timer := time.NewTimer(backoff)
		select {
		case <-probeCtx.Done():
			timer.Stop()
			return "", sshHostKeyProbeContextError(ctx, probeCtx.Err())
		case <-timer.C:
		}
		backoff *= 2
		if backoff > bounds.maxBackoff {
			backoff = bounds.maxBackoff
		}
	}
}

func sshHostKeyProbeContextError(parent context.Context, err error) error {
	if parentErr := parent.Err(); parentErr != nil {
		return parentErr
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: %w", errSSHHostKeyUnavailable, context.DeadlineExceeded)
	}
	return err
}

func terminalSSHHostKeyProbeError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, errSSHHostKeyUnsupported) || strings.Contains(err.Error(), "no common algorithm for host key") {
		return errSSHHostKeyUnsupported
	}
	return nil
}

type sshHostKeyAttempt struct {
	key          []byte
	fingerprint  string
	authComplete bool
}

func probeSSHHostKeyOnce(ctx context.Context, address string, port int, signer ssh.Signer, attemptTimeout time.Duration) (sshHostKeyAttempt, error) {
	probeCtx, cancel := context.WithTimeout(ctx, attemptTimeout)
	defer cancel()
	target := net.JoinHostPort(address, strconv.Itoa(port))
	conn, err := (&net.Dialer{}).DialContext(probeCtx, "tcp", target)
	if err != nil {
		return sshHostKeyAttempt{}, err
	}
	defer conn.Close()
	if deadline, ok := probeCtx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	stopClose := context.AfterFunc(probeCtx, func() { conn.Close() })
	defer stopClose()
	var hostKey ssh.PublicKey
	sshConn, _, _, sshErr := ssh.NewClientConn(conn, target, &ssh.ClientConfig{
		User:              "canter",
		Auth:              []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyAlgorithms: []string{ssh.KeyAlgoED25519},
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			if key.Type() != ssh.KeyAlgoED25519 {
				return errSSHHostKeyUnsupported
			}
			hostKey = key
			return nil
		},
		Timeout: attemptTimeout,
	})
	if sshConn != nil {
		_ = sshConn.Close()
	}
	if hostKey == nil {
		if sshErr == nil {
			return sshHostKeyAttempt{}, fmt.Errorf("SSH handshake completed without a host key")
		}
		return sshHostKeyAttempt{}, sshErr
	}
	attempt := sshHostKeyAttempt{key: append([]byte(nil), hostKey.Marshal()...), fingerprint: ssh.FingerprintSHA256(hostKey)}
	if sshErr == nil || isSSHAuthenticationFailure(sshErr) {
		attempt.authComplete = true
	}
	return attempt, sshErr
}

func isSSHAuthenticationFailure(err error) bool {
	return err != nil && strings.Contains(err.Error(), "ssh: unable to authenticate")
}

func (c *Client) DestroyVPS(ctx context.Context, plan VPSPlan) (State, error) {
	var prior State
	found, err := c.m1.GetOptional(ctx, stateKey(plan.Spec), &prior)
	if err != nil {
		return prior, err
	}
	if !found {
		// A tombstone prevents a worker that lost its DB lease from starting
		// a late create after expiry cancelled an as-yet uncreated VM.
		tombstone := State{Sandbox: plan.Spec.Metadata.Name, Phase: "destroyed"}
		_, written, err := c.m1.PutJSONIfAbsent(ctx, stateKey(plan.Spec), tombstone)
		if err != nil {
			return State{}, err
		}
		if written {
			return tombstone, nil
		}
	}
	state, err := c.Destroy(ctx, plan.Spec)
	if err != nil {
		return state, err
	}
	// DELETE acceptance alone does not prove removal or that allocation stopped.
	for _, resource := range state.Resources {
		_, err := c.compute.Server(ctx, resource.ID)
		if !compute.IsNotFound(err) {
			if err != nil {
				return state, err
			}
			return state, fmt.Errorf("VM deletion is still in progress")
		}
	}
	return state, nil
}

func (c *Client) VPSBillingResources(ctx context.Context, plan VPSPlan) ([]BillingResource, error) {
	var state State
	found, err := c.m1.GetOptional(ctx, stateKey(plan.Spec), &state)
	if err != nil || !found {
		return nil, err
	}
	meter, ok := c.compute.(interface {
		ServerShape(context.Context, string) (compute.Shape, error)
	})
	if !ok {
		return nil, fmt.Errorf("VM metering unavailable")
	}
	out := []BillingResource{}
	for _, resource := range state.Resources {
		server, err := c.compute.Server(ctx, resource.ID)
		if compute.IsNotFound(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if server.Metadata["canter.sandbox"] != plan.Spec.Metadata.Name || server.Metadata["canter.managed"] != "true" {
			return nil, fmt.Errorf("VM ownership changed")
		}
		shape, err := meter.ServerShape(ctx, resource.ID)
		if err != nil {
			return nil, err
		}
		if shape.VCPU < 1 || shape.Memory < 1 {
			return nil, fmt.Errorf("invalid observed VM allocation")
		}
		out = append(out, BillingResource{ID: "compute/" + resource.ID, Kind: "compute", Units: int64(max(shape.VCPU, (shape.Memory+1023)/1024))})
	}
	return out, nil
}
