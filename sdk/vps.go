package sdk

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/canter0/canter/internal/provider/compute"
	"golang.org/x/crypto/ssh"
)

// VPSPlan is private control-plane evidence. Provider identifiers and bootstrap
// scripts are never included in the public proposal or model observations.
type VPSPlan struct {
	ComputeRegion string        `json:"computeRegion,omitempty"`
	Spec          Spec          `json:"spec"`
	Shape         compute.Shape `json:"shape"`
	ImageID       string        `json:"imageId"`
	Networks      []string      `json:"networks"`
	ConfigDrive   bool          `json:"configDrive,omitempty"`
}

type VPSRequest struct {
	// Set only by the control plane from its list of allowed regions.
	ComputeRegion string `json:"-"`
	Name          string `json:"name"`
	VCPUs         int    `json:"vcpus"`
	MemoryMiB     int    `json:"memoryMiB"`
	DiskGiB       int    `json:"diskGiB"`
	SSHPublicKey  string `json:"sshPublicKey"`
	SSHCIDR       string `json:"sshCidr"`
	ForSeconds    int    `json:"forSeconds"`
	// ImageID pins a specific provider image instead of the default alias.
	ImageID string `json:"imageId,omitempty"`
}

func (r VPSRequest) ValidateDimensions() error {
	if !safeName.MatchString(r.Name) {
		return fmt.Errorf("server name must start with a letter and contain up to 48 lowercase letters, numbers, or hyphens")
	}
	if r.VCPUs < 1 || r.VCPUs > 32 || r.MemoryMiB < 512 || r.MemoryMiB > 131072 || r.DiskGiB < 10 || r.DiskGiB > 2048 {
		return fmt.Errorf("requested VM dimensions are outside supported bounds")
	}
	if r.ForSeconds != 0 && (r.ForSeconds < 300 || r.ForSeconds > 604800) {
		return fmt.Errorf("temporary servers require a duration from 5 minutes to 7 days; use 0 for no automatic expiry")
	}
	return nil
}

func (r *VPSRequest) Validate() error {
	if err := r.ValidateDimensions(); err != nil {
		return err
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

// A region belongs to one VPS. Never switch the shared client used by other
// workspaces. Older plans with no pin continue on the original default.
func (c *Client) forVPSRegion(region string) (*Client, error) {
	if region == "" {
		return c, nil
	}
	provider, ok := c.compute.(*compute.Client)
	if !ok {
		return nil, fmt.Errorf("regional VPS compute is unavailable")
	}
	regional := *c
	regional.compute = provider.WithRegion(region)
	return &regional, nil
}

func (c *Client) PlanVPS(ctx context.Context, workspace, id string, request VPSRequest) (VPSPlan, error) {
	if err := request.Validate(); err != nil {
		return VPSPlan{}, err
	}
	if !safeM1Segment.MatchString(workspace) || !safeM1Segment.MatchString(id) {
		return VPSPlan{}, fmt.Errorf("invalid VPS ownership namespace")
	}
	var shape compute.Shape
	var image string
	var networks []string
	c, err := c.forVPSRegion(request.ComputeRegion)
	if err != nil {
		return VPSPlan{}, err
	}
	if request.ImageID != "" {
		resolver, ok := c.compute.(interface {
			ResolveSizePinned(context.Context, int, int, int, string) (compute.Shape, string, []string, error)
		})
		if !ok {
			return VPSPlan{}, fmt.Errorf("pinned VM images are unavailable")
		}
		shape, image, networks, err = resolver.ResolveSizePinned(ctx, request.VCPUs, request.MemoryMiB, request.DiskGiB, request.ImageID)
		if err == nil && image != request.ImageID {
			return VPSPlan{}, fmt.Errorf("pinned VM image changed during allocation")
		}
	} else {
		resolver, ok := c.compute.(interface {
			ResolveSize(context.Context, int, int, int, string) (compute.Shape, string, []string, error)
		})
		if !ok {
			return VPSPlan{}, fmt.Errorf("VM catalog is unavailable")
		}
		shape, image, networks, err = resolver.ResolveSize(ctx, request.VCPUs, request.MemoryMiB, request.DiskGiB, "ubuntu-24.04")
	}
	if err != nil {
		return VPSPlan{}, err
	}
	imageLabel := "ubuntu-24.04"
	if request.ImageID != "" {
		imageLabel = request.ImageID
	}
	spec := Spec{APIVersion: APIVersion, Kind: "Sandbox", Metadata: Metadata{Name: VPSAllocationName(workspace, id)}, Spec: Desired{Intent: "Standalone VPS " + request.Name, Compute: ComputeSpec{Class: "vps", Image: imageLabel, Replicas: 1, Bootstrap: vpsBootstrap(request)}, M1: M1Spec{Prefix: "workspaces/" + workspace + "/vps/" + id}, Policy: Policy{MaxReplicas: 1}}}
	return VPSPlan{ComputeRegion: request.ComputeRegion, Spec: spec, Shape: shape, ImageID: image, Networks: networks}, nil
}

func VPSAllocationName(workspace, id string) string {
	identity := sha256.Sum256([]byte(workspace + "/" + id))
	return "vps-" + hex.EncodeToString(identity[:16])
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
install -d -m 755 -o root -g root /run/sshd
sshd -t
systemctl restart ssh
systemctl is-active --quiet ssh
ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub -E sha256 | awk '{print $2}'`
}

// ApplyVPS reuses the fenced lifecycle without a second model-generated plan.
// Recovery cannot recreate a destroyed server or substitute another shape.
func (c *Client) ApplyVPS(ctx context.Context, plan VPSPlan) (State, error) {
	c, err := c.forVPSRegion(plan.ComputeRegion)
	if err != nil {
		return State{}, err
	}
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
		if err = c.reconcileCreation(ctx, spec, key, &state, plan.ConfigDrive); err != nil {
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
	result.State.bootReceipt = state.bootReceipt
	return result.State, nil
}

type detachedPolicyProvider interface {
	PrepareManagedTCP(context.Context, compute.ManagedTCPExposureRequest) (compute.SecurityPolicy, error)
}

func newSSHPreparation(spec Spec, serverID string) *ExposureIntent {
	sum := sha256.Sum256([]byte(spec.Spec.M1.Prefix))
	now := time.Now().UTC()
	return &ExposureIntent{OperationID: "expose-" + newID(), ServerID: serverID, Name: spec.Metadata.Name + "-ssh", Ownership: fmt.Sprintf("sha256:%x", sum), Protocol: "tcp", Port: 22, Phase: "preparing", MutationUnresolved: true, CreatedAt: now, AttemptedAt: &now}
}

// prepareVPSSSH never attaches a policy. Re-entry can adopt a provable
// partial but cannot issue a second create on an indeterminate response.
func (c *Client) prepareVPSSSH(ctx context.Context, key string, state *State, claim *ExposureIntent) error {
	provider, ok := c.compute.(detachedPolicyProvider)
	if !ok {
		return fmt.Errorf("detached SSH preparation is unavailable")
	}
	intent := state.ExposureIntent
	req := compute.ManagedTCPExposureRequest{ServerID: claim.ServerID, Name: claim.Name, Ownership: claim.Ownership, Port: claim.Port}
	if intent.ServerID != req.ServerID || intent.Name != req.Name || intent.Ownership != req.Ownership || intent.Protocol != "tcp" || intent.Port != 22 {
		return fmt.Errorf("SSH preparation does not match the approved VM")
	}
	var policy compute.SecurityPolicy
	var err error
	if intent.OperationID == claim.OperationID {
		policy, err = provider.PrepareManagedTCP(ctx, req)
		if err != nil {
			return fmt.Errorf("prepare detached SSH policy: %w", err)
		}
	} else {
		var partial *compute.AmbiguousManagedResourceError
		_, _, err = c.compute.FindManagedTCPExposure(ctx, req)
		if !errors.As(err, &partial) || partial.OwnedPolicy == nil || partial.OwnedPolicy.ID == "" || partial.OwnedPolicy.PortID == "" || partial.OwnedPolicy.Port != 22 || partial.OwnedPolicy.RuleID == "" {
			return fmt.Errorf("SSH policy preparation is unresolved")
		}
		policy = *partial.OwnedPolicy
	}
	prepared, err := c.mutateExposureState(ctx, key, intent.OperationID, func(current *State, e *ExposureIntent) (bool, error) {
		if current.Phase != "creating" || current.CreationIntent == nil || current.CreationIntent.OperationID != state.CreationIntent.OperationID || len(current.CreationIntent.Resources) != 1 || current.CreationIntent.Resources[0].AttemptID != state.CreationIntent.Resources[0].AttemptID || e.Phase != "preparing" || e.ServerID != req.ServerID {
			return false, &lifecycleFenceError{message: "SSH preparation lost its lifecycle fence"}
		}
		if policy.ID == "" {
			// Preparation was skipped before any mutation. Retain the
			// original post-proof claim path for this allocation.
			current.ExposureIntent = nil
			return true, nil
		}
		e.Prepared = &policy
		e.Phase = "prepared"
		e.MutationUnresolved = false
		return true, nil
	})
	if err != nil {
		if isLifecycleFenceError(err) && policy.ID != "" {
			if cleanupErr := c.cleanupExposureAfterFence(context.WithoutCancel(ctx), key, intent.OperationID, policy.ID); cleanupErr != nil {
				return fmt.Errorf("%w; cleanup: %v", err, cleanupErr)
			}
		}
		return err
	}
	*state = prepared
	return nil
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

type vpsBootReceipt struct {
	sandbox, server, key, operation string
	proof                           BootProof
}

// VerifiedVPSHostFingerprint reuses evidence only for the same allocation
// in this apply. An empty result requires the ordinary durable lookup.
func (s State) VerifiedVPSHostFingerprint(plan VPSPlan) string {
	r := s.bootReceipt
	if r == nil || s.Phase != "ready" || s.Sandbox != r.sandbox || plan.Spec.Metadata.Name != r.sandbox ||
		s.CreationIntent == nil || s.CreationIntent.OperationID != r.operation || s.CreationIntent.ImageID != plan.ImageID ||
		len(s.Resources) != 1 || s.Resources[0].ID != r.server || len(s.ProofKeys) != 1 || s.ProofKeys[0] != r.key {
		return ""
	}
	value, _ := vpsFingerprint(plan, r.proof)
	return value
}

func (c *Client) VPSHostFingerprint(ctx context.Context, plan VPSPlan) (string, error) {
	var state State
	if err := c.m1.Get(ctx, stateKey(plan.Spec), &state); err != nil {
		return "", err
	}
	if len(state.ProofKeys) != 1 {
		return "", fmt.Errorf("VM boot proof is unavailable")
	}
	var proof BootProof
	if err := c.m1.Get(ctx, state.ProofKeys[0], &proof); err != nil {
		return "", err
	}
	return vpsFingerprint(plan, proof)
}

func vpsFingerprint(plan VPSPlan, proof BootProof) (string, error) {
	value, err := base64.StdEncoding.DecodeString(proof.MessageBase64)
	if err != nil || proof.Sandbox != plan.Spec.Metadata.Name || proof.Status != "booted" || proof.ExitCode != 0 || !strings.HasPrefix(strings.TrimSpace(string(value)), "SHA256:") {
		return "", fmt.Errorf("VM has no verified SSH host fingerprint")
	}
	return strings.TrimSpace(string(value)), nil
}

func (c *Client) DestroyVPS(ctx context.Context, plan VPSPlan) (State, error) {
	c, err := c.forVPSRegion(plan.ComputeRegion)
	if err != nil {
		return State{}, err
	}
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
	c, err := c.forVPSRegion(plan.ComputeRegion)
	if err != nil {
		return nil, err
	}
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
