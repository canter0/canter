package controlplane

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/canter0/canter/sdk"
)

type nodeWatchKey struct {
	workspaceID string
	system      string
}

func (s *Service) subscribeNodeWatch(workspaceID, systemName string) chan struct{} {
	key := nodeWatchKey{workspaceID: workspaceID, system: systemName}
	ch := make(chan struct{})
	s.nodeWatchMu.Lock()
	if s.nodeWatchListeners == nil {
		s.nodeWatchListeners = make(map[nodeWatchKey]map[chan struct{}]struct{})
	}
	if s.nodeWatchListeners[key] == nil {
		s.nodeWatchListeners[key] = make(map[chan struct{}]struct{})
	}
	s.nodeWatchListeners[key][ch] = struct{}{}
	s.nodeWatchMu.Unlock()
	return ch
}

func (s *Service) unsubscribeNodeWatch(workspaceID, systemName string, ch chan struct{}) {
	key := nodeWatchKey{workspaceID: workspaceID, system: systemName}
	s.nodeWatchMu.Lock()
	if listeners := s.nodeWatchListeners[key]; listeners != nil {
		delete(listeners, ch)
		if len(listeners) == 0 {
			delete(s.nodeWatchListeners, key)
		}
	}
	s.nodeWatchMu.Unlock()
}

func (s *Service) NotifyNodeChanged(workspaceID, systemName string) {
	key := nodeWatchKey{workspaceID: workspaceID, system: systemName}
	s.nodeWatchMu.Lock()
	listeners := s.nodeWatchListeners[key]
	delete(s.nodeWatchListeners, key)
	for ch := range listeners {
		close(ch)
	}
	s.nodeWatchMu.Unlock()
}

func (s *Service) NotifyNodeChangedForSystem(system sdk.System) {
	parts := strings.Split(strings.Trim(system.Spec.M1.Prefix, "/"), "/")
	if len(parts) == 4 && parts[0] == "workspaces" && parts[2] == "systems" && parts[3] == system.Metadata.Name {
		s.NotifyNodeChanged(parts[1], system.Metadata.Name)
	}
}

func nodeSnapshotETag(snapshot sdk.NodeSnapshot) string {
	if snapshot.Generation != "" {
		return snapshot.Generation
	}
	var desired any
	if snapshot.Desired != nil {
		desired = struct {
			Version        string            `json:"version"`
			ArtifactSHA    string            `json:"artifactSha256"`
			ArtifactFormat string            `json:"artifactFormat,omitempty"`
			Replicas       int               `json:"replicas"`
			Environment    map[string]string `json:"environment,omitempty"`
		}{snapshot.Desired.Version, snapshot.Desired.ArtifactSHA, snapshot.Desired.ArtifactFormat, snapshot.Desired.Replicas, snapshot.Desired.Environment}
	}
	var control any
	if snapshot.Control != nil {
		control = struct {
			ID     string `json:"id"`
			Action string `json:"action"`
		}{snapshot.Control.ID, snapshot.Control.Action}
	}
	payload, _ := json.Marshal(struct {
		Desired       any                    `json:"desired,omitempty"`
		Control       any                    `json:"control,omitempty"`
		RuntimePlan   *sdk.RuntimePlan       `json:"runtimePlan,omitempty"`
		RuntimeAction *sdk.NodeRuntimeAction `json:"runtimeAction,omitempty"`
	}{desired, control, snapshot.RuntimePlan, snapshot.RuntimeAction})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

type NodeGatewayEngine interface {
	NodeSnapshot(context.Context, sdk.System) (sdk.NodeSnapshot, error)
	NodeArtifact(context.Context, sdk.System, string, string) ([]byte, error)
	NodeManifest(context.Context, sdk.System, string) ([]byte, error)
	NodeBlob(context.Context, sdk.System, string) ([]byte, error)
	PutNodeObserved(context.Context, sdk.System, sdk.ObservedRelease) error
	PutNodeControlAck(context.Context, sdk.System, string, time.Time) error
	PutNodeRuntimeActionResult(context.Context, sdk.System, sdk.RuntimeActionResult) error
}

func (s *Service) CreateNodeEnrollment(ctx context.Context, workspaceID, systemName string) (NodeEnrollment, error) {
	record, err := s.Store.GetSystem(ctx, workspaceID, systemName)
	if err != nil {
		return NodeEnrollment{}, err
	}
	prefix := strings.TrimRight(record.Contract.Spec.M1.Prefix, "/")
	if prefix == "" {
		return NodeEnrollment{}, fmt.Errorf("system has no durable state prefix")
	}
	return s.Store.CreateNodeEnrollment(ctx, workspaceID, systemName, prefix)
}

// PrepareNodeBootstrap is the dispatcher boundary: it creates the scoped,
// one-time enrollment and returns exactly the SDK input needed for cloud-init.
func (s *Service) PrepareNodeBootstrap(ctx context.Context, workspaceID, systemName string) (NodeEnrollment, sdk.NodeBootstrapConfig, error) {
	gatewayURL := strings.TrimSpace(s.NodeGatewayURL)
	parsed, err := url.Parse(gatewayURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return NodeEnrollment{}, sdk.NodeBootstrapConfig{}, fmt.Errorf("node gateway URL must be an absolute HTTPS URL")
	}
	enrollment, err := s.CreateNodeEnrollment(ctx, workspaceID, systemName)
	if err != nil {
		return NodeEnrollment{}, sdk.NodeBootstrapConfig{}, err
	}
	config := sdk.NodeBootstrapConfig{GatewayURL: strings.TrimRight(gatewayURL, "/"), EnrollmentID: enrollment.ID, EnrollmentToken: enrollment.EnrollmentToken}
	return enrollment, config, nil
}

func (s *Service) nodeSystem(ctx context.Context, node NodeInstallation) (sdk.System, error) {
	record, err := s.Store.GetSystem(ctx, node.WorkspaceID, node.System)
	if err != nil {
		return sdk.System{}, err
	}
	if strings.TrimRight(record.Contract.Spec.M1.Prefix, "/") != node.M1Prefix {
		return sdk.System{}, fmt.Errorf("%w: node scope no longer matches system", ErrForbidden)
	}
	return record.Contract, nil
}

func (s *Service) NodeSnapshot(ctx context.Context, node NodeInstallation) (sdk.NodeSnapshot, error) {
	if s.NodeGateway == nil {
		return sdk.NodeSnapshot{}, fmt.Errorf("node gateway engine is unavailable")
	}
	system, err := s.nodeSystem(ctx, node)
	if err != nil {
		return sdk.NodeSnapshot{}, err
	}
	return s.NodeGateway.NodeSnapshot(ctx, system)
}

func (s *Service) NodeArtifact(ctx context.Context, node NodeInstallation, digest string) ([]byte, error) {
	if s.NodeGateway == nil {
		return nil, fmt.Errorf("node gateway engine is unavailable")
	}
	if len(digest) != sha256.Size*2 {
		return nil, fmt.Errorf("invalid artifact digest")
	}
	if _, err := hex.DecodeString(digest); err != nil || digest != strings.ToLower(digest) {
		return nil, fmt.Errorf("invalid artifact digest")
	}
	system, err := s.nodeSystem(ctx, node)
	if err != nil {
		return nil, err
	}
	ownedKey := ""
	if _, staged, lookupErr := s.Store.DeploymentArtifact(ctx, node.WorkspaceID, digest); lookupErr == nil {
		ownedKey = staged.Key
	} else if !errors.Is(lookupErr, ErrNotFound) {
		return nil, lookupErr
	}
	return s.NodeGateway.NodeArtifact(ctx, system, digest, ownedKey)
}

func validNodeObjectDigest(digest string) bool {
	if len(digest) != sha256.Size*2 || digest != strings.ToLower(digest) {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

func (s *Service) NodeManifest(ctx context.Context, node NodeInstallation, digest string) ([]byte, error) {
	if s.NodeGateway == nil {
		return nil, fmt.Errorf("node gateway engine is unavailable")
	}
	if !validNodeObjectDigest(digest) {
		return nil, fmt.Errorf("invalid manifest digest")
	}
	system, err := s.nodeSystem(ctx, node)
	if err != nil {
		return nil, err
	}
	return s.NodeGateway.NodeManifest(ctx, system, digest)
}

func (s *Service) NodeBlob(ctx context.Context, node NodeInstallation, digest string) ([]byte, error) {
	if s.NodeGateway == nil {
		return nil, fmt.Errorf("node gateway engine is unavailable")
	}
	if !validNodeObjectDigest(digest) {
		return nil, fmt.Errorf("invalid blob digest")
	}
	system, err := s.nodeSystem(ctx, node)
	if err != nil {
		return nil, err
	}
	return s.NodeGateway.NodeBlob(ctx, system, digest)
}

func (s *Service) PutNodeObserved(ctx context.Context, node NodeInstallation, observed sdk.ObservedRelease) error {
	if s.NodeGateway == nil {
		return fmt.Errorf("node gateway engine is unavailable")
	}
	system, err := s.nodeSystem(ctx, node)
	if err != nil {
		return err
	}
	if observed.System != node.System || observed.SchemaVersion != "v1" {
		return fmt.Errorf("invalid observed state")
	}
	return s.NodeGateway.PutNodeObserved(ctx, system, observed)
}

func (s *Service) AckNodeControl(ctx context.Context, node NodeInstallation, id string) error {
	if s.NodeGateway == nil {
		return fmt.Errorf("node gateway engine is unavailable")
	}
	system, err := s.nodeSystem(ctx, node)
	if err != nil {
		return err
	}
	snapshot, err := s.NodeGateway.NodeSnapshot(ctx, system)
	if err != nil {
		return err
	}
	if snapshot.Control == nil || snapshot.Control.ID != id {
		return fmt.Errorf("%w: control is not current", ErrConflict)
	}
	return s.NodeGateway.PutNodeControlAck(ctx, system, id, time.Now().UTC())
}

func (s *Service) PutNodeRuntimeResult(ctx context.Context, node NodeInstallation, actionID string, result sdk.RuntimeActionResult) error {
	if s.NodeGateway == nil {
		return fmt.Errorf("node gateway engine is unavailable")
	}
	system, err := s.nodeSystem(ctx, node)
	if err != nil {
		return err
	}
	snapshot, err := s.NodeGateway.NodeSnapshot(ctx, system)
	if err != nil {
		return err
	}
	if snapshot.RuntimeAction == nil || snapshot.RuntimeAction.Action.ID != actionID || result.ID != actionID || !snapshot.RuntimeAction.Lease.ExpiresAt.After(time.Now().UTC()) {
		return fmt.Errorf("%w: runtime action is not currently authorized", ErrConflict)
	}
	return s.NodeGateway.PutNodeRuntimeActionResult(ctx, system, result)
}
