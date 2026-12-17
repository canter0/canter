package sdk

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/canter0/canter/internal/model"
	"github.com/canter0/canter/internal/provider/compute"
	"github.com/canter0/canter/internal/provider/m1"
)

type Client struct {
	model                 modelProvider
	compute               computeProvider
	m1                    objectStore
	createReconcileGrace  time.Duration
	managedLookupInterval time.Duration
}

type modelProvider interface {
	Probe(context.Context) model.ProbeResult
}

type computeProvider interface {
	Probe(context.Context) compute.ProbeResult
	Resolve(context.Context, string, string) (compute.Shape, string, []string, error)
	ResolvePinned(context.Context, string, string) (compute.Shape, string, []string, error)
	CreateManaged(context.Context, compute.ManagedServerRequest) (compute.Server, error)
	FindManagedServers(context.Context, string, string, string) ([]compute.Server, error)
	Server(context.Context, string) (compute.Server, error)
	WaitActive(context.Context, string) (compute.Server, error)
	Delete(context.Context, string) error
	ExposeManagedTCP(context.Context, compute.ManagedTCPExposureRequest) (compute.SecurityPolicy, error)
	FindManagedTCPExposure(context.Context, compute.ManagedTCPExposureRequest) (compute.SecurityPolicy, bool, error)
	DeleteSecurityPolicy(context.Context, string) error
}

type objectStore interface {
	Probe(context.Context) m1.ProbeResult
	Put(context.Context, string, []byte, string) error
	PutJSON(context.Context, string, any) error
	PutJSONIfAbsent(context.Context, string, any) (string, bool, error)
	PutJSONIfMatch(context.Context, string, string, any) (string, bool, error)
	Get(context.Context, string, any) error
	GetBytes(context.Context, string) ([]byte, error)
	GetJSONVersion(context.Context, string, any) (bool, string, error)
	GetOptional(context.Context, string, any) (bool, error)
	PresignPut(context.Context, string, time.Duration) (string, error)
	PresignGet(context.Context, string, time.Duration) (string, error)
}

type ProbeReport struct {
	StartedAt time.Time           `json:"startedAt"`
	ElapsedMS int64               `json:"elapsedMs"`
	Model     model.ProbeResult   `json:"model"`
	Compute   compute.ProbeResult `json:"compute"`
	M1        m1.ProbeResult      `json:"m1"`
}

func (r ProbeReport) OK() bool { return r.Model.OK && r.Compute.OK && r.M1.OK }

type Checkpoint struct {
	ID        string    `json:"id"`
	Sandbox   string    `json:"sandbox"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"createdAt"`
	Verified  bool      `json:"verified"`
}

type BootProof struct {
	Sandbox       string `json:"sandbox"`
	Status        string `json:"status"`
	ExitCode      int    `json:"exitCode"`
	Hostname      string `json:"hostname"`
	MessageBase64 string `json:"messageBase64,omitempty"`
}

// UnmarshalJSON rejects proofs without an explicit exit code: a missing or
// null field would silently decode to success (0), so absence is an error.
func (p *BootProof) UnmarshalJSON(data []byte) error {
	type bootProofAlias BootProof
	var shadow struct {
		bootProofAlias
		ExitCode *int `json:"exitCode"`
	}
	if err := json.Unmarshal(data, &shadow); err != nil {
		return err
	}
	if shadow.ExitCode == nil {
		return fmt.Errorf("boot proof requires an exit code")
	}
	*p = BootProof(shadow.bootProofAlias)
	p.ExitCode = *shadow.ExitCode
	return nil
}

type State struct {
	// Request-local evidence. Never trust or rehydrate a fingerprint from
	// serialized state. Resumed applies read the signed boot receipt again.
	bootReceipt *vpsBootReceipt

	Sandbox         string          `json:"sandbox"`
	Phase           string          `json:"phase"`
	Class           string          `json:"class"`
	Image           string          `json:"image"`
	Resources       []Resource      `json:"resources"`
	Attempts        []Attempt       `json:"attempts,omitempty"`
	ProofKeys       []string        `json:"proofKeys"`
	CreatedAt       time.Time       `json:"createdAt"`
	DestroyedAt     *time.Time      `json:"destroyedAt,omitempty"`
	Failure         string          `json:"failure,omitempty"`
	NetworkPolicies []NetworkPolicy `json:"networkPolicies,omitempty"`
	CreationIntent  *CreationIntent `json:"creationIntent,omitempty"`
	ExposureIntent  *ExposureIntent `json:"exposureIntent,omitempty"`
}

type CreationIntent struct {
	OperationID  string                  `json:"operationId"`
	DesiredClass string                  `json:"desiredClass"`
	DesiredImage string                  `json:"desiredImage"`
	ShapeID      string                  `json:"shapeId"`
	ImageID      string                  `json:"imageId"`
	NetworkIDs   []string                `json:"networkIds"`
	Resources    []ComputeResourceIntent `json:"resources"`
	Phase        string                  `json:"phase"`
	CreatedAt    time.Time               `json:"createdAt"`
}

type ComputeResourceIntent struct {
	Replica           int        `json:"replica"`
	Name              string     `json:"name"`
	ProofKey          string     `json:"proofKey"`
	NetworkIndex      int        `json:"networkIndex"`
	ResourceID        string     `json:"resourceId,omitempty"`
	Phase             string     `json:"phase"`
	AttemptID         string     `json:"attemptId,omitempty"`
	CreateAttemptedAt *time.Time `json:"createAttemptedAt,omitempty"`
	ReconcileUntil    *time.Time `json:"reconcileUntil,omitempty"`
	ProofExpiresAt    *time.Time `json:"proofExpiresAt,omitempty"`
}

type ExposureIntent struct {
	Prepared           *compute.SecurityPolicy `json:"prepared,omitempty"`
	OperationID        string                  `json:"operationId"`
	ServerID           string                  `json:"serverId"`
	Name               string                  `json:"name"`
	Ownership          string                  `json:"ownership"`
	Protocol           string                  `json:"protocol"`
	Port               int                     `json:"port"`
	Phase              string                  `json:"phase"`
	MutationUnresolved bool                    `json:"mutationUnresolved,omitempty"`
	CreatedAt          time.Time               `json:"createdAt"`
	AttemptedAt        *time.Time              `json:"attemptedAt,omitempty"`
}

type NetworkPolicy struct {
	ID        string `json:"id"`
	PortID    string `json:"portId"`
	RuleID    string `json:"ruleId"`
	Name      string `json:"name,omitempty"`
	Ownership string `json:"ownership,omitempty"`
	Protocol  string `json:"protocol"`
	Port      int    `json:"port"`
}

type Attempt struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Failure string `json:"failure"`
}

type Resource struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Address string `json:"address,omitempty"`
}

type ApplyResult struct {
	OperationID string `json:"operationId"`
	Plan        Plan   `json:"plan"`
	State       State  `json:"state"`
	ReceiptKey  string `json:"receiptKey"`
	ElapsedMS   int64  `json:"elapsedMs"`
}

func NewFromEnv() (*Client, error) {
	computeClient, err := compute.NewFromEnv()
	if err != nil {
		return nil, err
	}
	m1Client, err := m1.NewFromEnv()
	if err != nil {
		return nil, err
	}
	return &Client{model: model.Client{}, compute: computeClient, m1: m1Client}, nil
}

func (c *Client) Probe(ctx context.Context) ProbeReport {
	started := time.Now()
	report := ProbeReport{StartedAt: started}
	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); report.Model = c.model.Probe(ctx) }()
	go func() { defer wg.Done(); report.Compute = c.compute.Probe(ctx) }()
	go func() { defer wg.Done(); report.M1 = c.m1.Probe(ctx) }()
	wg.Wait()
	report.ElapsedMS = time.Since(started).Milliseconds()
	return report
}

type Plan struct {
	SchemaVersion string      `json:"schemaVersion"`
	Summary       string      `json:"summary"`
	Operations    []Operation `json:"operations"`
	Model         string      `json:"model"`
	LatencyMS     int64       `json:"latencyMs"`
}

type Operation struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Class    string `json:"class,omitempty"`
	Image    string `json:"image,omitempty"`
	FlavorID string `json:"flavorId,omitempty"`
	ImageID  string `json:"imageId,omitempty"`
	Replicas int    `json:"replicas,omitempty"`
	Prefix   string `json:"prefix,omitempty"`
}

func (c *Client) Plan(ctx context.Context, spec Spec) (Plan, error) {
	if err := ctx.Err(); err != nil {
		return Plan{}, err
	}
	return CompileSandboxPlan(spec)
}

// CompileSandboxPlan lowers a validated spec into its deterministic operation
// list. No model and no credentialled provider are consulted, so `canter plan`
// works offline and cannot drift from the validated spec.
func CompileSandboxPlan(spec Spec) (Plan, error) {
	if err := spec.Validate(); err != nil {
		return Plan{}, err
	}
	if err := compute.ValidateUserData(bootScript(spec, "")); err != nil {
		return Plan{}, err
	}
	return Plan{SchemaVersion: "v1", Summary: spec.Spec.Intent, Operations: []Operation{
		{Kind: "m1.ensure", Name: spec.Metadata.Name, Prefix: spec.Spec.M1.Prefix},
		{Kind: "compute.ensure", Name: spec.Metadata.Name, Class: spec.Spec.Compute.Class, Image: spec.Spec.Compute.Image, FlavorID: spec.Spec.Compute.FlavorID, ImageID: spec.Spec.Compute.ImageID, Replicas: spec.Spec.Compute.Replicas},
	}}, nil
}

func (c *Client) Checkpoint(ctx context.Context, sandbox, prefix, message string) (Checkpoint, error) {
	if !safeName.MatchString(sandbox) {
		return Checkpoint{}, fmt.Errorf("invalid sandbox name")
	}
	if err := ValidateM1Prefix(prefix); err != nil {
		return Checkpoint{}, fmt.Errorf("invalid m1 prefix: %w", err)
	}
	cp := Checkpoint{ID: newID(), Sandbox: sandbox, Message: message, CreatedAt: time.Now().UTC()}
	key := strings.TrimRight(prefix, "/") + "/checkpoints/" + cp.ID + ".json"
	if err := c.m1.PutJSON(ctx, key, cp); err != nil {
		return Checkpoint{}, err
	}
	var readback Checkpoint
	if err := c.m1.Get(ctx, key, &readback); err != nil {
		return Checkpoint{}, fmt.Errorf("checkpoint write could not be read back: %w", err)
	}
	if readback.ID != cp.ID || readback.Message != cp.Message {
		return Checkpoint{}, fmt.Errorf("checkpoint readback did not match write")
	}
	cp.Verified = true
	return cp, nil
}

func (c *Client) Apply(ctx context.Context, spec Spec) (ApplyResult, error) {
	started := time.Now()
	if err := spec.Validate(); err != nil {
		return ApplyResult{}, err
	}
	stateKey := stateKey(spec)
	var prior State
	found, etag, err := c.m1.GetJSONVersion(ctx, stateKey, &prior)
	if err != nil {
		return ApplyResult{}, fmt.Errorf("read existing sandbox state: %w", err)
	}
	if found && prior.Sandbox != spec.Metadata.Name {
		return ApplyResult{}, fmt.Errorf("sandbox state does not belong to requested sandbox")
	}
	if found && prior.Phase != "destroyed" && prior.Phase != "creating" {
		return ApplyResult{}, fmt.Errorf("sandbox %q already has live state in phase %s; inspect it with canter status", spec.Metadata.Name, prior.Phase)
	}
	plan, err := c.Plan(ctx, spec)
	if err != nil {
		return ApplyResult{}, err
	}
	state := prior
	if !found || prior.Phase == "destroyed" {
		state, err = c.createIntent(ctx, spec, stateKey, found, etag)
		if err != nil {
			return ApplyResult{}, err
		}
	} else if err := validateCreationIntent(spec, state); err != nil {
		return ApplyResult{}, err
	}
	if err := c.reconcileCreation(ctx, spec, stateKey, &state, false); err != nil {
		return ApplyResult{OperationID: state.CreationIntent.OperationID, Plan: plan, State: state, ElapsedMS: time.Since(started).Milliseconds()}, err
	}
	opID := state.CreationIntent.OperationID
	receiptKey := fmt.Sprintf("%s/receipts/%s.json", strings.TrimRight(spec.Spec.M1.Prefix, "/"), opID)
	result := ApplyResult{OperationID: opID, Plan: plan, State: state, ReceiptKey: receiptKey, ElapsedMS: time.Since(started).Milliseconds()}
	if err := c.m1.PutJSON(ctx, receiptKey, result); err != nil {
		return ApplyResult{}, err
	}
	return result, nil
}

func (c *Client) createIntent(ctx context.Context, spec Spec, key string, replacing bool, etag string) (State, error) {
	var shape compute.Shape
	var imageID string
	var networkIDs []string
	var err error
	if spec.Spec.Compute.FlavorID != "" || spec.Spec.Compute.ImageID != "" {
		shape, imageID, networkIDs, err = c.compute.ResolvePinned(ctx, spec.Spec.Compute.FlavorID, spec.Spec.Compute.ImageID)
		if err == nil && (shape.ID != spec.Spec.Compute.FlavorID || imageID != spec.Spec.Compute.ImageID) {
			err = fmt.Errorf("resolved compute allocation does not match the pinned flavor and image")
		}
	} else {
		shape, imageID, networkIDs, err = c.compute.Resolve(ctx, spec.Spec.Compute.Class, spec.Spec.Compute.Image)
	}
	if err != nil {
		return State{}, err
	}
	return c.createResolvedIntent(ctx, spec, key, replacing, etag, shape, imageID, networkIDs)
}

func (c *Client) createResolvedIntent(ctx context.Context, spec Spec, key string, replacing bool, etag string, shape compute.Shape, imageID string, networkIDs []string) (State, error) {
	// The rendered wrapper only grows with the proof URL; reject a bootstrap
	// that cannot fit even before the exact script exists.
	if err := compute.ValidateUserData(bootScript(spec, "")); err != nil {
		return State{}, err
	}
	opID := newID()
	networkIDs = rotate(networkIDs, opID)
	createdAt := time.Now().UTC()
	intent := &CreationIntent{
		OperationID: opID, DesiredClass: spec.Spec.Compute.Class, DesiredImage: spec.Spec.Compute.Image,
		ShapeID: shape.ID, ImageID: imageID, NetworkIDs: append([]string(nil), networkIDs...), Phase: "creating", CreatedAt: createdAt,
	}
	proofKeys := make([]string, 0, spec.Spec.Compute.Replicas)
	for i := 0; i < spec.Spec.Compute.Replicas; i++ {
		proofKey := fmt.Sprintf("%s/proofs/%s-%d.json", strings.TrimRight(spec.Spec.M1.Prefix, "/"), opID, i+1)
		intent.Resources = append(intent.Resources, ComputeResourceIntent{Replica: i + 1, Name: fmt.Sprintf("canter-%s-%d", spec.Metadata.Name, i+1), ProofKey: proofKey, Phase: "pending"})
		proofKeys = append(proofKeys, proofKey)
	}
	state := State{
		Sandbox: spec.Metadata.Name, Phase: "creating", Class: spec.Spec.Compute.Class, Image: spec.Spec.Compute.Image,
		ProofKeys: proofKeys, CreatedAt: createdAt, CreationIntent: intent,
	}
	// This write is the mutation boundary: no provider create may occur before
	// the complete deterministic intent is durable.
	var written bool
	var err error
	if replacing {
		_, written, err = c.m1.PutJSONIfMatch(ctx, key, etag, state)
	} else {
		_, written, err = c.m1.PutJSONIfAbsent(ctx, key, state)
	}
	if err != nil {
		return State{}, fmt.Errorf("persist compute creation intent: %w", err)
	}
	if !written {
		return State{}, fmt.Errorf("sandbox %q creation intent was concurrently claimed; retry after inspecting current state", spec.Metadata.Name)
	}
	return state, nil
}

func validateCreationIntent(spec Spec, state State) error {
	intent := state.CreationIntent
	if intent == nil || intent.OperationID == "" || intent.ShapeID == "" || intent.ImageID == "" || len(intent.NetworkIDs) == 0 {
		return fmt.Errorf("sandbox %q has legacy or incomplete creating state; refusing unsafe replay", spec.Metadata.Name)
	}
	if state.Sandbox != spec.Metadata.Name || intent.DesiredClass != spec.Spec.Compute.Class || intent.DesiredImage != spec.Spec.Compute.Image || len(intent.Resources) != spec.Spec.Compute.Replicas {
		return fmt.Errorf("sandbox %q creation intent does not match the requested spec", spec.Metadata.Name)
	}
	if spec.Spec.Compute.FlavorID != "" && (intent.ShapeID != spec.Spec.Compute.FlavorID || intent.ImageID != spec.Spec.Compute.ImageID) {
		return fmt.Errorf("sandbox %q creation intent does not match the pinned compute allocation", spec.Metadata.Name)
	}
	for index, resource := range intent.Resources {
		wantName := fmt.Sprintf("canter-%s-%d", spec.Metadata.Name, index+1)
		exhausted := resource.NetworkIndex == len(intent.NetworkIDs)
		unsafeCreating := resource.Phase == "creating" && (resource.AttemptID == "" || resource.CreateAttemptedAt == nil || resource.ReconcileUntil == nil)
		if resource.Replica != index+1 || resource.Name != wantName || resource.ProofKey == "" || resource.NetworkIndex < 0 || resource.NetworkIndex > len(intent.NetworkIDs) || (exhausted && resource.Phase != "pending") || unsafeCreating {
			return fmt.Errorf("sandbox %q has an invalid resource creation intent", spec.Metadata.Name)
		}
	}
	return nil
}

func (c *Client) creationReconcileGrace() time.Duration {
	if c.createReconcileGrace > 0 {
		return c.createReconcileGrace
	}
	return 30 * time.Second
}

func (c *Client) lookupInterval() time.Duration {
	if c.managedLookupInterval > 0 {
		return c.managedLookupInterval
	}
	return 250 * time.Millisecond
}

func (c *Client) reconcileCreation(ctx context.Context, spec Spec, key string, state *State, configDrive bool) error {
	waitCtx, stopWait := VPSWaitContext(ctx)
	defer stopWait()
	if err := waitCtx.Err(); err != nil {
		return err
	}
	operationID := state.CreationIntent.OperationID
	var preparation *ExposureIntent
	for index := range state.CreationIntent.Resources {
		resourceIntent := &state.CreationIntent.Resources[index]
		if resourceIntent.Phase == "ready" {
			continue
		}
		for resourceIntent.NetworkIndex < len(state.CreationIntent.NetworkIDs) {
			server, found, err := c.reconcileManagedServer(ctx, spec, state, resourceIntent)
			if err != nil {
				if compute.IsDuplicateManagedResource(err) {
					return c.escalateCreation(context.WithoutCancel(ctx), key, state, operationID, err)
				}
				_ = c.recordCreationFailure(context.WithoutCancel(ctx), key, state, operationID, -1, "", err, false)
				return err
			}
			if !found && resourceIntent.Phase == "creating" && resourceIntent.ReconcileUntil != nil && time.Now().Before(*resourceIntent.ReconcileUntil) {
				server, found, err = c.waitForManagedServerVisibility(ctx, spec, state, resourceIntent, *resourceIntent.ReconcileUntil)
				if err != nil {
					if compute.IsDuplicateManagedResource(err) {
						return c.escalateCreation(context.WithoutCancel(ctx), key, state, operationID, err)
					}
					_ = c.recordCreationFailure(context.WithoutCancel(ctx), key, state, operationID, -1, "", err, false)
					return err
				}
				if !found {
					cause := fmt.Errorf("compute create for %s remained ambiguous after reconciliation grace", resourceIntent.Name)
					return c.escalateCreation(context.WithoutCancel(ctx), key, state, operationID, cause)
				}
			}
			if !found && resourceIntent.Phase == "creating" && resourceIntent.ReconcileUntil != nil && !time.Now().Before(*resourceIntent.ReconcileUntil) {
				cause := fmt.Errorf("compute create for %s remained ambiguous after reconciliation grace", resourceIntent.Name)
				return c.escalateCreation(context.WithoutCancel(ctx), key, state, operationID, cause)
			}
			if !found {
				lifetime, err := bootProofLifetime(ctx)
				if err != nil {
					return err
				}
				proofURL, err := c.m1.PresignPut(ctx, resourceIntent.ProofKey, lifetime)
				if err != nil {
					return fmt.Errorf("create m1 proof URL: %w", err)
				}
				expiresAt := time.Now().UTC().Add(lifetime)
				userData := bootScript(spec, proofURL)
				if err := compute.ValidateUserData(userData); err != nil {
					return err
				}
				acquired, acquireErr := c.acquireResourceCreateAttempt(ctx, key, state, index, expiresAt)
				if acquireErr != nil {
					return acquireErr
				}
				*state = acquired
				resourceIntent = &state.CreationIntent.Resources[index]
				request := compute.ManagedServerRequest{
					Name: resourceIntent.Name, Sandbox: spec.Metadata.Name, OperationID: operationID,
					FlavorID: state.CreationIntent.ShapeID, ImageID: state.CreationIntent.ImageID, NetworkID: state.CreationIntent.NetworkIDs[resourceIntent.NetworkIndex], UserData: userData,
					ConfigDrive: configDrive,
				}
				reconcileUntil := *resourceIntent.ReconcileUntil
				created, createErr := c.compute.CreateManaged(ctx, request)
				matches, lookupErr := c.compute.FindManagedServers(ctx, spec.Metadata.Name, operationID, resourceIntent.Name)
				if lookupErr != nil {
					if createErr != nil {
						return fmt.Errorf("create compute failed (%v) and reconciliation failed: %w", createErr, lookupErr)
					}
					if created.ID == "" {
						return fmt.Errorf("reconcile created compute %s failed and provider returned no resource: %w", resourceIntent.Name, lookupErr)
					}
					server = created
				} else {
					switch len(matches) {
					case 0:
						if createErr != nil {
							server, found, lookupErr = c.waitForManagedServerVisibility(ctx, spec, state, resourceIntent, reconcileUntil)
							if lookupErr != nil {
								if compute.IsDuplicateManagedResource(lookupErr) {
									return c.escalateCreation(context.WithoutCancel(ctx), key, state, operationID, lookupErr)
								}
								return lookupErr
							}
							if !found {
								cause := fmt.Errorf("compute create for %s remained ambiguous after reconciliation grace: %w", resourceIntent.Name, createErr)
								return c.escalateCreation(context.WithoutCancel(ctx), key, state, operationID, cause)
							}
							break
						}
						if created.ID == "" {
							return fmt.Errorf("provider returned an empty compute resource")
						}
						server = created
					case 1:
						server = matches[0]
					default:
						return c.escalateCreation(context.WithoutCancel(ctx), key, state, operationID, &compute.DuplicateManagedResourceError{Kind: "compute resource", Identity: resourceIntent.Name, Count: len(matches)})
					}
				}
				attached, err := c.persistResourceAttachment(ctx, key, operationID, index, resourceIntent.AttemptID, server)
				if err != nil {
					if cleanupErr := c.cleanupComputeAfterFence(context.WithoutCancel(ctx), key, operationID, index, resourceIntent.AttemptID, server); cleanupErr != nil {
						return fmt.Errorf("%v; cleanup unrecorded compute %s: %w", err, server.ID, cleanupErr)
					}
					return err
				}
				*state = attached
				resourceIntent = &state.CreationIntent.Resources[index]
			} else if resourceIntent.Phase == "creating" {
				attached, attachErr := c.persistResourceAttachment(ctx, key, operationID, index, resourceIntent.AttemptID, server)
				if attachErr != nil {
					if cleanupErr := c.cleanupComputeAfterFence(context.WithoutCancel(ctx), key, operationID, index, resourceIntent.AttemptID, server); cleanupErr != nil {
						return fmt.Errorf("%v; cleanup stale compute %s: %w", attachErr, server.ID, cleanupErr)
					}
					return attachErr
				}
				*state = attached
				resourceIntent = &state.CreationIntent.Resources[index]
			}
			active, waitErr := c.compute.WaitActive(waitCtx, server.ID)
			if waitCtx.Err() != nil && ctx.Err() == nil {
				return waitCtx.Err()
			}
			if waitErr == nil {
				if _, ok := c.compute.(detachedPolicyProvider); ok && configDrive && len(state.CreationIntent.Resources) == 1 {
					preparation = newSSHPreparation(spec, active.ID)
				}
				activeState, persistErr := c.persistResourceActive(ctx, key, operationID, index, resourceIntent.AttemptID, active, preparation)
				if persistErr != nil {
					if isLifecycleFenceError(persistErr) {
						if cleanupErr := c.cleanupComputeAfterFence(context.WithoutCancel(ctx), key, operationID, index, resourceIntent.AttemptID, active); cleanupErr != nil {
							return fmt.Errorf("%v; cleanup late active compute %s: %w", persistErr, server.ID, cleanupErr)
						}
					}
					return persistErr
				}
				*state = activeState
				resourceIntent = &state.CreationIntent.Resources[index]
				break
			}
			if !compute.IsNetworkExhausted(waitErr) {
				_ = c.recordCreationFailure(context.WithoutCancel(ctx), key, state, operationID, -1, "", waitErr, false)
				return fmt.Errorf("wait for compute %s: %w", server.ID, waitErr)
			}
			if err := c.compute.Delete(ctx, server.ID); err != nil {
				return fmt.Errorf("network allocation failed and cleanup of compute %s also failed: %w", server.ID, err)
			}
			next, persistErr := c.persistExhaustedNetwork(ctx, key, operationID, index, resourceIntent.AttemptID, server.ID)
			if persistErr != nil {
				return persistErr
			}
			*state = next
			resourceIntent = &state.CreationIntent.Resources[index]
		}
		if resourceIntent.Phase != "active" {
			return fmt.Errorf("all eligible compute networks exhausted their address capacity")
		}
		// Once ACTIVE, the guest is booting independently. Only prepare
		// a detached policy here. Attachment requires the verified receipt.
		if preparation != nil && state.ExposureIntent != nil && state.ExposureIntent.Phase == "preparing" {
			if err := c.prepareVPSSSH(ctx, key, state, preparation); err != nil {
				return err
			}
			resourceIntent = &state.CreationIntent.Resources[index]
		}
		var proof BootProof
		if err := readBootProof(waitCtx, c.m1, resourceIntent.ProofKey, spec.Metadata.Name, resourceIntent.ProofExpiresAt, 2*time.Second, &proof); err != nil {
			if waitCtx.Err() != nil && ctx.Err() == nil {
				return waitCtx.Err()
			}
			var guestFailure *bootstrapFailure
			guestFailed := errors.As(err, &guestFailure)
			expired := errors.Is(err, ErrBootProofExpired)
			var ended *bootProofWaitEnded
			missingAtDeadline := errors.As(err, &ended) && ended.missing && errors.Is(err, context.DeadlineExceeded)
			autoDestroy := spec.Spec.Policy.OnBootFailure == OnBootFailureDestroy && (guestFailed || expired || missingAtDeadline)
			// Only a proven guest failure, a proven URL expiry, or an opted-in
			// deadline after a confirmed-missing read marks the operation
			// failed; everything else stays resumable. Storage and identity
			// errors never auto-delete, and a deadline that lands while the
			// proof store is unreadable is not absence evidence.
			terminal := guestFailed || expired || (autoDestroy && missingAtDeadline)
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 60*time.Second)
			defer cancel()
			if persistErr := c.recordCreationFailure(cleanupCtx, key, state, operationID, index, resourceIntent.AttemptID, err, terminal); persistErr != nil {
				return fmt.Errorf("%w; persist interrupted creation: %v; compute may still be billable; inspect with canter status or remove it with canter destroy", err, persistErr)
			}
			if autoDestroy {
				cleaned, cleanupErr := c.destroy(cleanupCtx, spec, operationID)
				if cleaned.Sandbox != "" {
					*state = cleaned
				}
				if cleanupErr != nil {
					return fmt.Errorf("%w; automatic cleanup incomplete: %v; compute may still be billable; inspect with canter status and run canter destroy if needed", err, cleanupErr)
				}
				return fmt.Errorf("%w; owned compute was destroyed after the boot failure", err)
			}
			return fmt.Errorf("%w; compute may still be billable; inspect with canter status or remove it with canter destroy", err)
		}
		ready, persistErr := c.persistResourceReady(ctx, key, operationID, index, resourceIntent.AttemptID)
		if persistErr != nil {
			return persistErr
		}
		*state = ready
		if ready.Phase == "ready" {
			if configDrive && len(ready.CreationIntent.Resources) == 1 {
				state.bootReceipt = &vpsBootReceipt{sandbox: spec.Metadata.Name, server: resourceIntent.ResourceID, key: resourceIntent.ProofKey, operation: operationID, proof: proof}
			}
			return nil
		}
	}
	// Recover an older or interrupted creation with all proofs already stored.
	ready, err := c.persistCreationReady(ctx, key, operationID)
	if err != nil {
		return err
	}
	*state = ready
	return nil
}

func (c *Client) acquireResourceCreateAttempt(ctx context.Context, key string, expected *State, resourceIndex int, proofExpiresAt time.Time) (State, error) {
	var current State
	found, etag, err := c.m1.GetJSONVersion(ctx, key, &current)
	if err != nil {
		return State{}, fmt.Errorf("read compute create attempt state: %w", err)
	}
	if !found || current.CreationIntent == nil || expected.CreationIntent == nil || current.CreationIntent.OperationID != expected.CreationIntent.OperationID || resourceIndex >= len(current.CreationIntent.Resources) || resourceIndex >= len(expected.CreationIntent.Resources) {
		return State{}, fmt.Errorf("compute creation intent changed before attempt acquisition")
	}
	if current.Phase != "creating" || current.CreationIntent.Phase != "creating" {
		return State{}, &lifecycleFenceError{message: fmt.Sprintf("compute operation %s cannot acquire a create attempt in phase %s", current.CreationIntent.OperationID, current.Phase)}
	}
	resource := &current.CreationIntent.Resources[resourceIndex]
	if resource.Phase != "pending" {
		return State{}, fmt.Errorf("compute create attempt for %s was concurrently claimed in phase %s", resource.Name, resource.Phase)
	}
	// The proof key signed moments ago belongs to the network snapshot the
	// caller resolved; a persisted drift means someone rotated networks
	// underneath us and this presigned URL must not be claimed.
	requested := expected.CreationIntent.Resources[resourceIndex]
	if resource.NetworkIndex != requested.NetworkIndex || resource.ProofKey != requested.ProofKey {
		return State{}, &lifecycleFenceError{message: "compute create attempt changed networks before it could acquire its proof key"}
	}
	attemptedAt := time.Now().UTC()
	reconcileUntil := attemptedAt.Add(c.creationReconcileGrace())
	resource.Phase = "creating"
	resource.AttemptID = newID()
	resource.CreateAttemptedAt = &attemptedAt
	resource.ReconcileUntil = &reconcileUntil
	resource.ProofExpiresAt = &proofExpiresAt
	_, written, err := c.m1.PutJSONIfMatch(ctx, key, etag, current)
	if err != nil {
		return State{}, fmt.Errorf("persist compute create attempt: %w", err)
	}
	if !written {
		return State{}, fmt.Errorf("compute create attempt for %s was concurrently claimed", resource.Name)
	}
	return current, nil
}

func (c *Client) reconcileManagedServer(ctx context.Context, spec Spec, state *State, intent *ComputeResourceIntent) (compute.Server, bool, error) {
	if intent.ResourceID != "" {
		server, err := c.compute.Server(ctx, intent.ResourceID)
		if err == nil {
			if server.Name != intent.Name || server.Metadata["canter.managed"] != "true" || server.Metadata["canter.sandbox"] != spec.Metadata.Name || server.Metadata["canter.operation"] != state.CreationIntent.OperationID || server.Metadata["canter.resource"] != intent.Name {
				return compute.Server{}, false, fmt.Errorf("compute resource %s no longer matches its durable creation intent", intent.ResourceID)
			}
			matches, lookupErr := c.compute.FindManagedServers(ctx, spec.Metadata.Name, state.CreationIntent.OperationID, intent.Name)
			if lookupErr != nil {
				return compute.Server{}, false, lookupErr
			}
			if len(matches) > 1 || (len(matches) == 1 && matches[0].ID != server.ID) {
				count := len(matches)
				if count < 2 {
					count = 2
				}
				return compute.Server{}, false, &compute.DuplicateManagedResourceError{Kind: "compute resource", Identity: intent.Name, Count: count}
			}
			return server, true, nil
		}
		if !compute.IsNotFound(err) {
			return compute.Server{}, false, fmt.Errorf("inspect intended compute %s: %w", intent.ResourceID, err)
		}
	}
	matches, err := c.compute.FindManagedServers(ctx, spec.Metadata.Name, state.CreationIntent.OperationID, intent.Name)
	if err != nil {
		return compute.Server{}, false, err
	}
	switch len(matches) {
	case 0:
		return compute.Server{}, false, nil
	case 1:
		return matches[0], true, nil
	default:
		return compute.Server{}, false, &compute.DuplicateManagedResourceError{Kind: "compute resource", Identity: intent.Name, Count: len(matches)}
	}
}

func (c *Client) waitForManagedServerVisibility(ctx context.Context, spec Spec, state *State, intent *ComputeResourceIntent, until time.Time) (compute.Server, bool, error) {
	ticker := time.NewTicker(c.lookupInterval())
	defer ticker.Stop()
	for {
		server, found, err := c.reconcileManagedServer(ctx, spec, state, intent)
		if err != nil || found {
			return server, found, err
		}
		remaining := time.Until(until)
		if remaining <= 0 {
			return compute.Server{}, false, nil
		}
		timer := time.NewTimer(remaining)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return compute.Server{}, false, ctx.Err()
		case <-timer.C:
			return compute.Server{}, false, nil
		case <-ticker.C:
			if !timer.Stop() {
				<-timer.C
			}
		}
	}
}

type lifecycleFenceError struct{ message string }

func (e *lifecycleFenceError) Error() string { return e.message }

func isLifecycleFenceError(err error) bool {
	var target *lifecycleFenceError
	return errors.As(err, &target)
}

func (c *Client) mutateCreationState(ctx context.Context, key, operationID string, resourceIndex int, attemptID string, mutate func(*State, *ComputeResourceIntent) (bool, error)) (State, error) {
	for retries := 0; retries < 8; retries++ {
		var current State
		found, etag, err := c.m1.GetJSONVersion(ctx, key, &current)
		if err != nil {
			return State{}, err
		}
		if !found || current.CreationIntent == nil || current.CreationIntent.OperationID != operationID || current.Phase == "destroying" || current.Phase == "destroyed" || current.CreationIntent.Phase == "destroying" || current.CreationIntent.Phase == "destroyed" {
			return State{}, &lifecycleFenceError{message: fmt.Sprintf("compute operation %s lost its lifecycle fence", operationID)}
		}
		var resource *ComputeResourceIntent
		if resourceIndex >= 0 {
			if resourceIndex >= len(current.CreationIntent.Resources) {
				return State{}, &lifecycleFenceError{message: fmt.Sprintf("compute operation %s resource intent changed", operationID)}
			}
			resource = &current.CreationIntent.Resources[resourceIndex]
			if attemptID != "" && resource.AttemptID != attemptID {
				return State{}, &lifecycleFenceError{message: fmt.Sprintf("compute operation %s attempt %s lost its lifecycle fence", operationID, attemptID)}
			}
		}
		changed, err := mutate(&current, resource)
		if err != nil {
			return State{}, err
		}
		if !changed {
			return current, nil
		}
		_, written, err := c.m1.PutJSONIfMatch(ctx, key, etag, current)
		if err != nil {
			return State{}, err
		}
		if written {
			return current, nil
		}
	}
	return State{}, fmt.Errorf("compute operation %s state changed continuously during transition", operationID)
}

func (c *Client) persistResourceAttachment(ctx context.Context, key, operationID string, resourceIndex int, attemptID string, server compute.Server) (State, error) {
	state, err := c.mutateCreationState(ctx, key, operationID, resourceIndex, attemptID, func(current *State, resource *ComputeResourceIntent) (bool, error) {
		if current.Phase != "creating" || current.CreationIntent.Phase != "creating" {
			return false, &lifecycleFenceError{message: fmt.Sprintf("compute operation %s cannot attach in phase %s", operationID, current.Phase)}
		}
		if resource.Phase == "attached" || resource.Phase == "active" || resource.Phase == "ready" {
			if resource.ResourceID != server.ID {
				return false, &lifecycleFenceError{message: fmt.Sprintf("compute attempt %s is already attached to another resource", attemptID)}
			}
			return false, nil
		}
		if resource.Phase != "creating" || attemptID == "" {
			return false, &lifecycleFenceError{message: fmt.Sprintf("compute attempt %s cannot attach in phase %s", attemptID, resource.Phase)}
		}
		resource.ResourceID = server.ID
		resource.Phase = "attached"
		updateResource(current, server)
		return true, nil
	})
	if err != nil {
		return State{}, fmt.Errorf("persist attached compute %s: %w", server.ID, err)
	}
	return state, nil
}

func (c *Client) persistResourceActive(ctx context.Context, key, operationID string, resourceIndex int, attemptID string, server compute.Server, preparation *ExposureIntent) (State, error) {
	state, err := c.mutateCreationState(ctx, key, operationID, resourceIndex, attemptID, func(current *State, resource *ComputeResourceIntent) (bool, error) {
		if current.Phase != "creating" || current.CreationIntent.Phase != "creating" || resource.ResourceID != server.ID {
			return false, &lifecycleFenceError{message: fmt.Sprintf("compute operation %s cannot record active resource %s", operationID, server.ID)}
		}
		if resource.Phase == "active" || resource.Phase == "ready" {
			return false, nil
		}
		if resource.Phase != "attached" {
			return false, &lifecycleFenceError{message: fmt.Sprintf("compute attempt %s cannot become active from %s", attemptID, resource.Phase)}
		}
		resource.Phase = "active"
		updateResource(current, server)
		// The first observer claims preparation in the same conditional
		// write as ACTIVE. A retry never replaces a prior claim.
		if preparation != nil && current.ExposureIntent == nil && len(current.Resources) == 1 && current.Resources[0].ID == preparation.ServerID {
			current.ExposureIntent = preparation
		}
		return true, nil
	})
	if err != nil {
		return State{}, fmt.Errorf("persist active compute %s: %w", server.ID, err)
	}
	return state, nil
}

func (c *Client) persistExhaustedNetwork(ctx context.Context, key, operationID string, resourceIndex int, attemptID, serverID string) (State, error) {
	state, err := c.mutateCreationState(ctx, key, operationID, resourceIndex, attemptID, func(current *State, resource *ComputeResourceIntent) (bool, error) {
		if current.Phase != "creating" || current.CreationIntent.Phase != "creating" || resource.ResourceID != serverID || (resource.Phase != "attached" && resource.Phase != "active") {
			return false, &lifecycleFenceError{message: fmt.Sprintf("compute attempt %s cannot record exhausted network", attemptID)}
		}
		current.Attempts = append(current.Attempts, Attempt{ID: serverID, Status: "DELETED", Failure: "network capacity exhausted"})
		removeResource(current, serverID)
		resource.ResourceID = ""
		resource.Phase = "pending"
		resource.AttemptID = ""
		resource.CreateAttemptedAt = nil
		resource.ReconcileUntil = nil
		resource.ProofExpiresAt = nil
		resource.NetworkIndex++
		// The previous proof URL is dead to this attempt; the next network gets
		// a fresh key so a stale upload can never be attributed to it.
		if resourceIndex >= len(current.ProofKeys) {
			return false, &lifecycleFenceError{message: fmt.Sprintf("compute operation %s proof key list changed", operationID)}
		}
		proofKey := fmt.Sprintf("%s/proofs/%s-%d-retry-%d.json", strings.TrimSuffix(key, "/state.json"), operationID, resource.Replica, resource.NetworkIndex)
		resource.ProofKey = proofKey
		current.ProofKeys[resourceIndex] = proofKey
		return true, nil
	})
	if err != nil {
		return State{}, fmt.Errorf("persist exhausted network attempt: %w", err)
	}
	return state, nil
}

func (c *Client) persistResourceReady(ctx context.Context, key, operationID string, resourceIndex int, attemptID string) (State, error) {
	state, err := c.mutateCreationState(ctx, key, operationID, resourceIndex, attemptID, func(current *State, resource *ComputeResourceIntent) (bool, error) {
		if current.Phase != "creating" || current.CreationIntent.Phase != "creating" {
			return false, &lifecycleFenceError{message: fmt.Sprintf("compute operation %s cannot record proof-ready resource", operationID)}
		}
		if resource.Phase == "ready" {
			return false, nil
		}
		if resource.Phase != "active" {
			return false, &lifecycleFenceError{message: fmt.Sprintf("compute attempt %s cannot become ready from %s", attemptID, resource.Phase)}
		}
		resource.Phase = "ready"
		// Commit the sole resource and its parent under the very same
		// operation, attempt and object-version fences.
		if len(current.CreationIntent.Resources) == 1 {
			current.CreationIntent.Phase = "ready"
			current.Phase = "ready"
			current.Failure = ""
		}
		return true, nil
	})
	if err != nil {
		return State{}, fmt.Errorf("persist proof-ready compute: %w", err)
	}
	return state, nil
}

func (c *Client) persistCreationReady(ctx context.Context, key, operationID string) (State, error) {
	state, err := c.mutateCreationState(ctx, key, operationID, -1, "", func(current *State, _ *ComputeResourceIntent) (bool, error) {
		if current.Phase == "ready" && current.CreationIntent.Phase == "ready" {
			return false, nil
		}
		if current.Phase != "creating" || current.CreationIntent.Phase != "creating" {
			return false, &lifecycleFenceError{message: fmt.Sprintf("compute operation %s cannot become ready from %s", operationID, current.Phase)}
		}
		for _, resource := range current.CreationIntent.Resources {
			if resource.Phase != "ready" {
				return false, &lifecycleFenceError{message: fmt.Sprintf("compute operation %s has a resource in phase %s", operationID, resource.Phase)}
			}
		}
		current.CreationIntent.Phase = "ready"
		current.Phase = "ready"
		current.Failure = ""
		return true, nil
	})
	if err != nil {
		return State{}, fmt.Errorf("persist ready sandbox: %w", err)
	}
	return state, nil
}

func (c *Client) recordCreationFailure(ctx context.Context, key string, state *State, operationID string, resourceIndex int, attemptID string, cause error, terminal bool) error {
	persisted, err := c.mutateCreationState(ctx, key, operationID, resourceIndex, attemptID, func(current *State, resource *ComputeResourceIntent) (bool, error) {
		if current.Phase != "creating" || current.CreationIntent.Phase != "creating" {
			return false, &lifecycleFenceError{message: fmt.Sprintf("compute operation %s cannot record failure in phase %s", operationID, current.Phase)}
		}
		if resource != nil && resource.Phase != "active" {
			return false, &lifecycleFenceError{message: fmt.Sprintf("compute operation %s cannot record a boot failure for %s in phase %s", operationID, resource.Name, resource.Phase)}
		}
		current.Failure = cause.Error()
		if terminal {
			current.Phase = "failed"
			current.CreationIntent.Phase = "failed"
		}
		return true, nil
	})
	if err == nil {
		*state = persisted
	}
	return err
}

func (c *Client) escalateCreation(ctx context.Context, key string, state *State, operationID string, cause error) error {
	persisted, err := c.mutateCreationState(ctx, key, operationID, -1, "", func(current *State, _ *ComputeResourceIntent) (bool, error) {
		if current.Phase == "escalated" && current.CreationIntent.Phase == "escalated" {
			return false, nil
		}
		if current.Phase != "creating" || current.CreationIntent.Phase != "creating" {
			return false, &lifecycleFenceError{message: fmt.Sprintf("compute operation %s cannot escalate in phase %s", operationID, current.Phase)}
		}
		current.Phase = "escalated"
		current.CreationIntent.Phase = "escalated"
		current.Failure = cause.Error()
		return true, nil
	})
	if err != nil {
		return fmt.Errorf("%v; persist escalated creation: %w", cause, err)
	}
	*state = persisted
	return cause
}

func (c *Client) cleanupComputeAfterFence(ctx context.Context, key, operationID string, resourceIndex int, attemptID string, server compute.Server) error {
	var claimed bool
	var priorPhase string
	for retries := 0; retries < 8; retries++ {
		var current State
		found, etag, err := c.m1.GetJSONVersion(ctx, key, &current)
		if err != nil {
			return err
		}
		if !found || current.CreationIntent == nil || current.CreationIntent.OperationID != operationID || resourceIndex >= len(current.CreationIntent.Resources) {
			return nil
		}
		resource := &current.CreationIntent.Resources[resourceIndex]
		if resource.AttemptID != attemptID || resource.Phase == "destroyed" {
			return nil
		}
		// A live Destroy owns provider reconciliation while the state is
		// destroying. Only claim cleanup after that owner has escalated.
		if current.Phase != "escalated" {
			return nil
		}
		priorPhase = resource.Phase
		current.Phase = "cleanup"
		resource.Phase = "cleaning"
		resource.ResourceID = server.ID
		_, written, err := c.m1.PutJSONIfMatch(ctx, key, etag, current)
		if err != nil {
			return err
		}
		if written {
			claimed = true
			break
		}
	}
	if !claimed {
		return fmt.Errorf("compute cleanup could not acquire its lifecycle fence")
	}
	deleteErr := c.compute.Delete(ctx, server.ID)
	for retries := 0; retries < 8; retries++ {
		var current State
		found, etag, err := c.m1.GetJSONVersion(ctx, key, &current)
		if err != nil {
			return err
		}
		if !found || current.Phase != "cleanup" || current.CreationIntent == nil || current.CreationIntent.OperationID != operationID || resourceIndex >= len(current.CreationIntent.Resources) {
			return &lifecycleFenceError{message: "compute cleanup lost its lifecycle fence"}
		}
		resource := &current.CreationIntent.Resources[resourceIndex]
		if resource.AttemptID != attemptID || resource.Phase != "cleaning" || resource.ResourceID != server.ID {
			return &lifecycleFenceError{message: "compute cleanup resource fence changed"}
		}
		current.Phase = "escalated"
		resource.Phase = "destroyed"
		removeResource(&current, server.ID)
		if deleteErr != nil {
			resource.Phase = priorPhase
			current.Failure = fmt.Sprintf("cleanup stale compute %s: %v", server.ID, deleteErr)
		}
		_, written, err := c.m1.PutJSONIfMatch(ctx, key, etag, current)
		if err != nil {
			return err
		}
		if written {
			return deleteErr
		}
	}
	return fmt.Errorf("compute cleanup state changed continuously")
}

func updateResource(state *State, server compute.Server) {
	for index := range state.Resources {
		if state.Resources[index].ID == server.ID || state.Resources[index].Name == server.Name {
			state.Resources[index] = Resource{ID: server.ID, Name: server.Name, Status: server.Status, Address: server.IPv4()}
			return
		}
	}
	state.Resources = append(state.Resources, Resource{ID: server.ID, Name: server.Name, Status: server.Status, Address: server.IPv4()})
}

func removeResource(state *State, id string) {
	for index := range state.Resources {
		if state.Resources[index].ID == id {
			state.Resources = append(state.Resources[:index], state.Resources[index+1:]...)
			return
		}
	}
}

func (c *Client) Status(ctx context.Context, spec Spec) (State, error) {
	if err := spec.Validate(); err != nil {
		return State{}, err
	}
	var state State
	if err := c.m1.Get(ctx, stateKey(spec), &state); err != nil {
		return State{}, err
	}
	if state.Sandbox != spec.Metadata.Name {
		return State{}, fmt.Errorf("sandbox state does not belong to requested sandbox")
	}
	if state.Phase == "destroyed" {
		return state, nil
	}
	if state.Phase == "cleanup" {
		return state, fmt.Errorf("sandbox cleanup is already in progress")
	}
	for i := range state.Resources {
		if state.Resources[i].Status == "DELETED" {
			continue
		}
		server, err := c.compute.Server(ctx, state.Resources[i].ID)
		if err != nil {
			return State{}, err
		}
		state.Resources[i].Status = server.Status
		state.Resources[i].Address = server.IPv4()
	}
	return state, nil
}

func (c *Client) Destroy(ctx context.Context, spec Spec) (State, error) {
	return c.destroy(ctx, spec, "")
}

// destroy removes compute owned by the durable intents. When
// expectedFailedOperation is set the caller must still own the failed
// operation that triggered cleanup: a newer create attempt, a replacement
// apply, or an explicit destroy ends that ownership and fails closed.
func (c *Client) destroy(ctx context.Context, spec Spec, expectedFailedOperation string) (State, error) {
	if err := spec.Validate(); err != nil {
		return State{}, err
	}
	var state State
	key := stateKey(spec)
	found, etag, err := c.m1.GetJSONVersion(ctx, key, &state)
	if err != nil {
		return State{}, err
	}
	if !found {
		return State{}, fmt.Errorf("sandbox state is missing")
	}
	if state.Sandbox != spec.Metadata.Name {
		return State{}, fmt.Errorf("sandbox state does not belong to requested sandbox")
	}
	if expectedFailedOperation != "" && (state.CreationIntent == nil || state.CreationIntent.OperationID != expectedFailedOperation || state.Phase != "failed") {
		return State{}, &lifecycleFenceError{message: "boot cleanup no longer owns the failed operation"}
	}
	if state.Phase == "destroyed" {
		return state, nil
	}
	creationOperationID := ""
	if state.CreationIntent != nil {
		creationOperationID = state.CreationIntent.OperationID
	}
	exposureOperationID := ""
	exposureUnresolved := false
	if state.ExposureIntent != nil {
		exposureOperationID = state.ExposureIntent.OperationID
		exposureUnresolved = state.ExposureIntent.MutationUnresolved || state.ExposureIntent.Phase == "creating" || state.ExposureIntent.Phase == "destroying" || state.ExposureIntent.Phase == "cleaning"
	}
	if state.Phase != "destroying" {
		state.Phase = "destroying"
		state.Failure = ""
		if state.CreationIntent != nil {
			state.CreationIntent.Phase = "destroying"
		}
		if state.ExposureIntent != nil {
			state.ExposureIntent.Phase = "destroying"
			state.ExposureIntent.MutationUnresolved = exposureUnresolved
		}
		if _, written, writeErr := c.m1.PutJSONIfMatch(ctx, key, etag, state); writeErr != nil {
			return State{}, fmt.Errorf("record destroying state: %w", writeErr)
		} else if !written {
			return State{}, fmt.Errorf("sandbox lifecycle changed before destroy could acquire its fence")
		}
	}
	escalate := func(cause error) (State, error) {
		persisted, persistErr := c.mutateDestroyState(context.WithoutCancel(ctx), key, creationOperationID, exposureOperationID, func(current *State) (bool, error) {
			current.Phase = "escalated"
			current.Failure = cause.Error()
			if current.CreationIntent != nil {
				current.CreationIntent.Phase = "escalated"
			}
			if current.ExposureIntent != nil {
				current.ExposureIntent.Phase = "escalated"
			}
			return true, nil
		})
		if persistErr != nil {
			return state, fmt.Errorf("%v; persist interrupted destroy: %w", cause, persistErr)
		}
		state = persisted
		return state, cause
	}
	if state.CreationIntent == nil && len(state.Resources) > 0 {
		return escalate(fmt.Errorf("cannot safely destroy compute resources without a durable creation operation"))
	}
	policies := make(map[string]NetworkPolicy)
	if state.ExposureIntent == nil && len(state.NetworkPolicies) > 0 {
		return escalate(fmt.Errorf("cannot safely destroy network policies without a durable exposure operation"))
	}
	if state.ExposureIntent != nil {
		intent := state.ExposureIntent
		for _, policy := range state.NetworkPolicies {
			if policy.Name == intent.Name && policy.Ownership == intent.Ownership && policy.Protocol == intent.Protocol && policy.Port == intent.Port {
				policies[policy.ID] = policy
			}
		}
		request := compute.ManagedTCPExposureRequest{ServerID: intent.ServerID, Name: intent.Name, Ownership: intent.Ownership, Port: intent.Port}
		policy, recovered, lookupErr := c.compute.FindManagedTCPExposure(ctx, request)
		if lookupErr != nil {
			// A proven-owned partial (created but never attached) is safe to
			// use for cleanup only: deleting it removes the leftover policy.
			// Everything else still fails closed.
			var ambiguous *compute.AmbiguousManagedResourceError
			if errors.As(lookupErr, &ambiguous) && ambiguous.OwnedPolicy != nil && ambiguous.OwnedPolicy.ID != "" && ambiguous.OwnedPolicy.PortID != "" && ambiguous.OwnedPolicy.Port == intent.Port {
				policy, recovered = *ambiguous.OwnedPolicy, true
			} else if compute.IsDuplicateManagedResource(lookupErr) {
				return escalate(fmt.Errorf("reconcile public endpoint before destroy: %w", lookupErr))
			} else {
				// A retry after the VM was already deleted cannot rediscover
				// the policy by server port. Continue only when the VM is
				// provably gone and an exact owned policy was persisted.
				if _, serverErr := c.compute.Server(ctx, intent.ServerID); serverErr == nil || !compute.IsNotFound(serverErr) || len(policies) == 0 {
					return escalate(fmt.Errorf("reconcile public endpoint before destroy: %w", lookupErr))
				}
			}
		}
		if recovered {
			mapped := NetworkPolicy{ID: policy.ID, PortID: policy.PortID, RuleID: policy.RuleID, Name: intent.Name, Ownership: intent.Ownership, Protocol: intent.Protocol, Port: policy.Port}
			policies[policy.ID] = mapped
			// Record the adopted policy under the destroy fence before any VM
			// delete so a later failed policy delete can still be completed.
			persisted, persistErr := c.mutateDestroyState(ctx, key, creationOperationID, exposureOperationID, func(current *State) (bool, error) {
				for _, existing := range current.NetworkPolicies {
					if existing.ID == mapped.ID {
						return false, nil
					}
				}
				current.NetworkPolicies = append(current.NetworkPolicies, mapped)
				return true, nil
			})
			if persistErr != nil {
				return state, fmt.Errorf("persist recovered public endpoint policy %s: %w", policy.ID, persistErr)
			}
			state = persisted
		} else if intent.MutationUnresolved && len(policies) == 0 {
			return escalate(fmt.Errorf("public endpoint operation %s is still in flight with no visible exact managed policy", exposureOperationID))
		}
	}
	if state.CreationIntent != nil {
		for index := range state.CreationIntent.Resources {
			resourceIntent := state.CreationIntent.Resources[index]
			servers, lookupErr := c.ownedServersForDestroy(ctx, spec, creationOperationID, resourceIntent)
			if lookupErr != nil {
				return escalate(lookupErr)
			}
			if resourceIntent.Phase != "destroyed" && len(servers) == 0 && (resourceIntent.Phase == "creating" || resourceIntent.ResourceID != "") {
				return escalate(fmt.Errorf("compute resource %s is unresolved with no visible exact managed resource", resourceIntent.Name))
			}
			for _, server := range servers {
				if deleteErr := c.compute.Delete(ctx, server.ID); deleteErr != nil {
					return escalate(fmt.Errorf("delete compute %s: %w", server.ID, deleteErr))
				}
			}
			persisted, persistErr := c.mutateDestroyState(ctx, key, creationOperationID, exposureOperationID, func(current *State) (bool, error) {
				if index >= len(current.CreationIntent.Resources) {
					return false, &lifecycleFenceError{message: "creation resources changed during destroy"}
				}
				current.CreationIntent.Resources[index].Phase = "destroyed"
				for resourceIndex := range current.Resources {
					if current.Resources[resourceIndex].Name == resourceIntent.Name {
						current.Resources[resourceIndex].Status = "DELETED"
					}
				}
				return true, nil
			})
			if persistErr != nil {
				return state, fmt.Errorf("persist deleted compute %s: %w", resourceIntent.Name, persistErr)
			}
			state = persisted
		}
	}
	for _, policy := range policies {
		if deleteErr := c.compute.DeleteSecurityPolicy(ctx, policy.ID); deleteErr != nil {
			return escalate(fmt.Errorf("delete network policy %s: %w", policy.ID, deleteErr))
		}
		persisted, persistErr := c.mutateDestroyState(ctx, key, creationOperationID, exposureOperationID, func(current *State) (bool, error) {
			filtered := current.NetworkPolicies[:0]
			for _, existing := range current.NetworkPolicies {
				if existing.ID != policy.ID {
					filtered = append(filtered, existing)
				}
			}
			current.NetworkPolicies = filtered
			return true, nil
		})
		if persistErr != nil {
			return state, fmt.Errorf("persist deleted network policy %s: %w", policy.ID, persistErr)
		}
		state = persisted
	}
	if state.ExposureIntent != nil && state.ExposureIntent.Phase != "destroyed" {
		persisted, persistErr := c.mutateDestroyState(ctx, key, creationOperationID, exposureOperationID, func(current *State) (bool, error) {
			current.ExposureIntent.Phase = "destroyed"
			current.ExposureIntent.MutationUnresolved = false
			return true, nil
		})
		if persistErr != nil {
			return state, fmt.Errorf("persist deleted public endpoint: %w", persistErr)
		}
		state = persisted
	}
	persisted, persistErr := c.mutateDestroyState(ctx, key, creationOperationID, exposureOperationID, func(current *State) (bool, error) {
		now := time.Now().UTC()
		current.Phase = "destroyed"
		current.DestroyedAt = &now
		current.Failure = ""
		if current.CreationIntent != nil {
			current.CreationIntent.Phase = "destroyed"
		}
		if current.ExposureIntent != nil {
			current.ExposureIntent.Phase = "destroyed"
			current.ExposureIntent.MutationUnresolved = false
		}
		return true, nil
	})
	if persistErr != nil {
		return state, persistErr
	}
	state = persisted
	receiptKey := fmt.Sprintf("%s/receipts/destroy-%s.json", strings.TrimRight(spec.Spec.M1.Prefix, "/"), newID())
	if err := c.m1.PutJSON(ctx, receiptKey, state); err != nil {
		return State{}, err
	}
	return state, nil
}

func (c *Client) mutateDestroyState(ctx context.Context, key, creationOperationID, exposureOperationID string, mutate func(*State) (bool, error)) (State, error) {
	for retries := 0; retries < 8; retries++ {
		var current State
		found, etag, err := c.m1.GetJSONVersion(ctx, key, &current)
		if err != nil {
			return State{}, err
		}
		if !found || current.Phase != "destroying" || (creationOperationID != "" && (current.CreationIntent == nil || current.CreationIntent.OperationID != creationOperationID)) || (exposureOperationID != "" && (current.ExposureIntent == nil || current.ExposureIntent.OperationID != exposureOperationID)) {
			return State{}, &lifecycleFenceError{message: "destroy operation lost its lifecycle fence"}
		}
		changed, err := mutate(&current)
		if err != nil {
			return State{}, err
		}
		if !changed {
			return current, nil
		}
		_, written, err := c.m1.PutJSONIfMatch(ctx, key, etag, current)
		if err != nil {
			return State{}, err
		}
		if written {
			return current, nil
		}
	}
	return State{}, fmt.Errorf("destroy state changed continuously during transition")
}

func (c *Client) ownedServersForDestroy(ctx context.Context, spec Spec, operationID string, intent ComputeResourceIntent) ([]compute.Server, error) {
	matches, err := c.compute.FindManagedServers(ctx, spec.Metadata.Name, operationID, intent.Name)
	if err != nil {
		return nil, fmt.Errorf("reconcile compute %s before destroy: %w", intent.Name, err)
	}
	owned := make(map[string]compute.Server, len(matches)+1)
	for _, server := range matches {
		owned[server.ID] = server
	}
	if intent.ResourceID != "" {
		server, inspectErr := c.compute.Server(ctx, intent.ResourceID)
		if inspectErr == nil {
			if server.Name != intent.Name || server.Metadata["canter.managed"] != "true" || server.Metadata["canter.sandbox"] != spec.Metadata.Name || server.Metadata["canter.operation"] != operationID || server.Metadata["canter.resource"] != intent.Name {
				return nil, fmt.Errorf("compute resource %s does not belong to fenced operation %s", intent.ResourceID, operationID)
			}
			owned[server.ID] = server
		} else if !compute.IsNotFound(inspectErr) {
			return nil, fmt.Errorf("inspect compute %s before destroy: %w", intent.ResourceID, inspectErr)
		}
	}
	servers := make([]compute.Server, 0, len(owned))
	for _, server := range owned {
		servers = append(servers, server)
	}
	return servers, nil
}

func stateKey(spec Spec) string { return strings.TrimRight(spec.Spec.M1.Prefix, "/") + "/state.json" }

var receiptHost = regexp.MustCompile(`^[a-zA-Z0-9.-]+$`)

func bootScript(spec Spec, proofURL string) string {
	// Sandbox setup replaces the guest resolver and restricts outbound traffic.
	// Keep one address from before that change for a TLS-verified retry. The
	// normal request still uses DNS and the original signed URL.
	resolve, retry := "", ""
	if u, err := url.Parse(proofURL); err == nil && u.Scheme == "https" && receiptHost.MatchString(u.Hostname()) && u.Port() == "" && strings.HasPrefix(spec.Spec.Intent, "Canter sandbox for ") {
		resolve = `canter_ip=$(timeout 5 getent ahostsv4 '` + u.Hostname() + `' 2>/dev/null | awk 'NR==1 && $1 ~ /^[0-9.]+$/ {print $1}')` + "\n"
		retry = ` || { [ -n "$canter_ip" ] && canter_upload --resolve '` + u.Hostname() + `:443:'"$canter_ip"; }`
	}
	// The scratch directory and its trap keep the proof, rc file, and log out
	// of a shared /tmp while tee still streams them to cloud-init's console.
	return "#!/bin/sh\nset +e\ncanter_dir=$(umask 077; mktemp -d) || exit 1\ncanter_log=\"$canter_dir/bootstrap.log\"\ncanter_rc_file=\"$canter_dir/rc\"\ncanter_proof=\"$canter_dir/proof.json\"\ntrap 'rm -f \"$canter_log\" \"$canter_rc_file\" \"$canter_proof\"; rmdir \"$canter_dir\"' EXIT\n" + resolve + "(\n(\nset -eu\n" + spec.Spec.Compute.Bootstrap + "\n)\nprintf '%s' \"$?\" > \"$canter_rc_file\"\n) 2>&1 | tee \"$canter_log\"\n" +
		"canter_rc=$(cat \"$canter_rc_file\") || exit 1\nif [ \"$canter_rc\" -eq 0 ]; then canter_status=booted; else canter_status=failed; fi\ncanter_message_b64=$(tail -n 1 \"$canter_log\" | tail -c 4096 | base64 | tr -d '\\n')\ncanter_hostname=$(hostname | tr -cd 'a-zA-Z0-9._-')\n" +
		fmt.Sprintf(`printf '{"sandbox":"%s","status":"%%s","exitCode":%%s,"hostname":"%%s","messageBase64":"%%s"}' "$canter_status" "$canter_rc" "$canter_hostname" "$canter_message_b64" > "$canter_proof"
canter_upload() {
  curl -q -fsS --connect-timeout 5 --max-time 15 --retry 5 --retry-all-errors --retry-max-time 90 -X PUT -H 'Content-Type: application/json' --data-binary "@$canter_proof" "$@" --url '%s'
}
canter_upload%s || {
  printf '%%s\n' 'Canter could not upload the boot proof' >&2
  [ "$canter_rc" -ne 0 ] || exit 1
}
exit "$canter_rc"
`, spec.Metadata.Name, strings.ReplaceAll(proofURL, "'", "'\"'\"'"), retry)
}

type proofStore interface {
	GetOptional(context.Context, string, any) (bool, error)
}

// ErrBootProofExpired means the proof never arrived and its signed upload URL
// is provably gone. The guest outcome is unknown, not necessarily a failure.
var ErrBootProofExpired = errors.New("boot proof is missing and its upload URL has expired")

// IsBootProofMissing excludes cancellation, storage failures and invalid
// receipts. It is not evidence that the old allocation has been removed.
func IsBootProofMissing(err error) bool {
	var ended *bootProofWaitEnded
	return errors.Is(err, ErrBootProofExpired) || (errors.As(err, &ended) && ended.missing && errors.Is(ended, context.DeadlineExceeded))
}

// bootstrapFailure is the one terminal guest outcome: the guest itself ran
// the bootstrap to completion and reported a nonzero exit code.
type bootstrapFailure struct{ cause error }

func (e *bootstrapFailure) Error() string { return e.cause.Error() }

// bootProofWaitEnded marks a proof wait ended by the caller's context rather
// than by proof content. missing records whether a successful read established
// the proof's absence before the wait ended: a failed read never provides
// absence evidence, so only missing allows destructive deadline handling.
type bootProofWaitEnded struct {
	cause   error
	missing bool
}

func (e *bootProofWaitEnded) Error() string {
	if errors.Is(e.cause, context.Canceled) {
		return "waiting for compute boot proof: " + e.cause.Error()
	}
	return "compute became active but did not write boot proof before deadline: " + e.cause.Error()
}

func (e *bootProofWaitEnded) Unwrap() error { return e.cause }

func waitForProofInterval(ctx context.Context, store proofStore, key, sandbox string, expiresAt *time.Time, interval time.Duration) error {
	return readBootProof(ctx, store, key, sandbox, expiresAt, interval, nil)
}

func readBootProof(ctx context.Context, store proofStore, key, sandbox string, expiresAt *time.Time, interval time.Duration, receipt *BootProof) error {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	readFailures := 0
	missing := false
	for {
		if err := ctx.Err(); err != nil {
			return &bootProofWaitEnded{cause: err, missing: missing}
		}
		var proof BootProof
		found, err := store.GetOptional(ctx, key, &proof)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return &bootProofWaitEnded{cause: ctxErr, missing: err == nil && !found}
		}
		missing = err == nil && !found
		if err != nil {
			// A failed read is not a failed guest. Retry briefly before giving up;
			// only a successfully read receipt can establish boot success.
			readFailures++
			if readFailures >= 3 {
				return fmt.Errorf("read compute boot proof: %w", err)
			}
		} else {
			readFailures = 0
			if found {
				if err := classifyProof(proof, sandbox); err != nil {
					return err
				}
				if receipt != nil {
					*receipt = proof
				}
				return nil
			}
			if expiresAt != nil && !time.Now().Before(*expiresAt) {
				return ErrBootProofExpired
			}
		}
		select {
		case <-ctx.Done():
			return &bootProofWaitEnded{cause: ctx.Err(), missing: missing}
		case <-tick.C:
		}
	}
}

// classifyProof accepts only a proof bound to the expected sandbox with a
// consistent status/exit-code pair. Anything else — foreign, truncated, or
// internally contradictory — is a generic non-terminal error that never
// echoes untrusted proof content.
func classifyProof(proof BootProof, sandbox string) error {
	if proof.Sandbox != sandbox {
		return fmt.Errorf("compute boot proof is malformed or belongs to a different sandbox")
	}
	switch {
	case proof.Status == "booted" && proof.ExitCode == 0:
		return nil
	case proof.Status == "failed" && proof.ExitCode >= 1 && proof.ExitCode <= 255:
		message := "bootstrap reported failure"
		if decoded, decodeErr := base64.StdEncoding.DecodeString(proof.MessageBase64); decodeErr == nil && strings.TrimSpace(string(decoded)) != "" {
			message = strings.TrimSpace(string(decoded))
		}
		return &bootstrapFailure{cause: fmt.Errorf("compute bootstrap failed on %s with exit code %d: %s", proof.Hostname, proof.ExitCode, message)}
	default:
		return fmt.Errorf("compute boot proof is malformed or belongs to a different sandbox")
	}
}

// bootProofLifetime bounds the signed proof upload URL to the caller's own
// deadline plus a small grace that deliberately tolerates a final late write
// landing just after apply gives up. Without a deadline the default is one
// hour; deadlines beyond 24h are refused outright.
func bootProofLifetime(ctx context.Context) (time.Duration, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		return time.Hour, nil
	}
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return 0, context.DeadlineExceeded
	}
	if remaining > 24*time.Hour-2*time.Minute {
		return 0, fmt.Errorf("apply deadline is too long for a boot proof URL (maximum lifetime 24h)")
	}
	return remaining + 2*time.Minute, nil
}

func newID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func rotate(values []string, seed string) []string {
	if len(values) < 2 {
		return values
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(seed))
	start := int(h.Sum32() % uint32(len(values)))
	out := append([]string(nil), values[start:]...)
	return append(out, values[:start]...)
}
