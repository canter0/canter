package compute

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/canter0/canter/internal/computeclass"
	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"
)

type Client struct {
	http    *http.Client
	config  config
	mu      sync.Mutex
	session session
	lookups singleflight.Group
}

const maxProviderJSONBody = 16 << 20

func providerHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		// Provider endpoints can return redirects. Never forward Keystone tokens or
		// authentication request bodies to a redirect target.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type config struct {
	AuthURL, Username, Password, ProjectName, ProjectDomainID, Region string
}

type session struct {
	Token, ComputeURL, ImageURL, NetworkURL, ProjectID string
	Expires                                            time.Time
}

type ProbeResult struct {
	OK       bool          `json:"ok"`
	Latency  time.Duration `json:"latency"`
	Servers  int           `json:"servers"`
	Shapes   int           `json:"shapes"`
	Images   int           `json:"images"`
	Networks int           `json:"networks"`
	Error    string        `json:"error,omitempty"`
}

type Shape struct {
	ID, Name         string
	VCPU, Memory, GB int
}

type Server struct {
	ID        string               `json:"id"`
	Name      string               `json:"name"`
	Status    string               `json:"status"`
	Metadata  map[string]string    `json:"metadata"`
	Fault     *Fault               `json:"fault,omitempty"`
	Addresses map[string][]Address `json:"addresses,omitempty"`
}

type Address struct {
	Addr    string `json:"addr"`
	Version int    `json:"version"`
	Type    string `json:"OS-EXT-IPS:type"`
}

func (s Server) IPv4() string {
	for _, addresses := range s.Addresses {
		for _, address := range addresses {
			if address.Version == 4 && address.Addr != "" {
				return address.Addr
			}
		}
	}
	return ""
}

type Fault struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Details string `json:"details,omitempty"`
}

type SecurityPolicy struct {
	ID, PortID, RuleID string
	Port               int
}

type ManagedServerRequest struct {
	Name, Sandbox, OperationID, FlavorID, ImageID, NetworkID, UserData string
	ConfigDrive                                                        bool
}

const maxEncodedUserDataBytes = 65535

// ValidateUserData fails before any provider request when a bootstrap script
// could never be accepted: Nova stores user_data base64-encoded with a 64KiB
// ceiling on the encoded form.
func ValidateUserData(data string) error {
	if size := base64.StdEncoding.EncodedLen(len(data)); size > maxEncodedUserDataBytes {
		return fmt.Errorf("compute user-data is %d bytes after base64 encoding; provider limit is %d bytes", size, maxEncodedUserDataBytes)
	}
	return nil
}

var allocationID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

// ValidAllocationID reports whether id can name one provider flavor, image,
// or network and nothing else: it is never a path, query, or list filter.
func ValidAllocationID(id string) bool { return allocationID.MatchString(id) }

type ManagedTCPExposureRequest struct {
	// A prepared policy must still refer to the same port and group when
	// it is attached. Do not replace a temporarily invisible policy.
	Prepared                  *SecurityPolicy
	ServerID, Name, Ownership string
	Port                      int
}

type DuplicateManagedResourceError struct {
	Kind, Identity string
	Count          int
}

func (e *DuplicateManagedResourceError) Error() string {
	return fmt.Sprintf("managed %s %q is ambiguous: found %d matches", e.Kind, e.Identity, e.Count)
}

func IsDuplicateManagedResource(err error) bool {
	var duplicate *DuplicateManagedResourceError
	return errors.As(err, &duplicate)
}

type AmbiguousManagedResourceError struct {
	Kind, Identity string
	Cause          error
	// OwnedPolicy is nonnil only when lookup uniquely matched the exact name
	// and ownership and identified the associated server port; completeness
	// or attachment remains ambiguous.
	OwnedPolicy *SecurityPolicy
}

func (e *AmbiguousManagedResourceError) Error() string {
	return fmt.Sprintf("managed %s %q has an unresolved provider outcome: %v", e.Kind, e.Identity, e.Cause)
}

func (e *AmbiguousManagedResourceError) Unwrap() error { return e.Cause }

func IsAmbiguousManagedResource(err error) bool {
	var ambiguous *AmbiguousManagedResourceError
	return errors.As(err, &ambiguous)
}

func IsNotFound(err error) bool { return isHTTPStatus(err, http.StatusNotFound) }

// HTTPError preserves the provider status code so reconciliation can make
// idempotent decisions without parsing an error string.
type HTTPError struct {
	StatusCode int
	Body       string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("compute request failed with HTTP %d", e.StatusCode)
}

// TransportError keeps the underlying cause available to errors.Is/errors.As
// without exposing the operator-configured endpoint in logs or API responses.
// net/http wraps transport failures in url.Error, whose default string includes
// the complete request URL.
type TransportError struct {
	Operation string
	Cause     error
}

func (e *TransportError) Error() string {
	operation := strings.ToLower(strings.TrimSpace(e.Operation))
	if operation == "" {
		operation = "request"
	}
	reason := "transport error"
	switch {
	case errors.Is(e.Cause, context.DeadlineExceeded):
		reason = "request timed out"
	case errors.Is(e.Cause, context.Canceled):
		reason = "request canceled"
	default:
		var timeout interface{ Timeout() bool }
		if errors.As(e.Cause, &timeout) && timeout.Timeout() {
			reason = "request timed out"
		}
	}
	return fmt.Sprintf("compute %s failed: %s", operation, reason)
}

func (e *TransportError) Unwrap() error { return e.Cause }

func privateTransportError(operation string, err error) error {
	if err == nil {
		return nil
	}
	var requestErr *url.Error
	if errors.As(err, &requestErr) {
		if requestErr.Op != "" {
			operation = requestErr.Op
		}
		err = requestErr.Err
	}
	return &TransportError{Operation: operation, Cause: err}
}

func isHTTPStatus(err error, status int) bool {
	var responseErr *HTTPError
	return errors.As(err, &responseErr) && responseErr.StatusCode == status
}

func NewFromEnv() (*Client, error) {
	cfg := config{
		AuthURL: os.Getenv("CANTER_COMPUTE_AUTH_URL"), Username: os.Getenv("CANTER_COMPUTE_USERNAME"), Password: os.Getenv("CANTER_COMPUTE_PASSWORD"),
		ProjectName: os.Getenv("CANTER_COMPUTE_PROJECT"), ProjectDomainID: os.Getenv("CANTER_COMPUTE_PROJECT_DOMAIN"), Region: os.Getenv("CANTER_COMPUTE_REGION"),
	}
	if cfg.AuthURL == "" || cfg.Username == "" || cfg.Password == "" || cfg.ProjectName == "" || cfg.ProjectDomainID == "" || cfg.Region == "" {
		return nil, fmt.Errorf("compute credentials are incomplete")
	}
	if !validProviderURL(cfg.AuthURL) {
		return nil, fmt.Errorf("compute auth URL must be an HTTPS URL without credentials, query, or fragment")
	}
	return &Client{config: cfg, http: providerHTTPClient(18 * time.Second)}, nil
}

// WithRegion returns a client for the same account pinned to another region,
// for workloads such as CI runners that live outside the default region.
func (c *Client) WithRegion(region string) *Client {
	cfg := c.config
	cfg.Region = region
	return &Client{config: cfg, http: c.http}
}

func validProviderURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	return u.Scheme == "http" && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()) != nil && net.ParseIP(u.Hostname()).IsLoopback())
}

func (c *Client) Probe(ctx context.Context) ProbeResult {
	start := time.Now()
	s, err := c.authenticate(ctx)
	if err != nil {
		return ProbeResult{Latency: time.Since(start), Error: err.Error()}
	}
	var servers []Server
	var shapes []Shape
	var images []image
	var networks []network
	er := make(chan error, 4)
	go func() {
		var x struct {
			Servers []Server `json:"servers"`
		}
		e := c.get(ctx, s.ComputeURL+"/servers/detail", &x)
		servers = x.Servers
		er <- e
	}()
	go func() {
		var x flavorList
		e := c.get(ctx, s.ComputeURL+"/flavors/detail", &x)
		shapes = x.shapes()
		er <- e
	}()
	go func() {
		var x struct {
			Images []image `json:"images"`
		}
		e := c.get(ctx, s.ImageURL+"/v2/images?limit=100", &x)
		images = x.Images
		er <- e
	}()
	go func() {
		var x struct {
			Networks []network `json:"networks"`
		}
		e := c.get(ctx, s.NetworkURL+"/v2.0/networks", &x)
		networks = x.Networks
		er <- e
	}()
	for range 4 {
		if err := <-er; err != nil {
			return ProbeResult{Latency: time.Since(start), Error: err.Error()}
		}
	}
	return ProbeResult{OK: true, Latency: time.Since(start), Servers: len(servers), Shapes: len(shapes), Images: len(images), Networks: len(networks)}
}

func (c *Client) Resolve(ctx context.Context, class, imageAlias string) (Shape, string, []string, error) {
	return c.resolveShape(ctx, imageAlias, "", func(shapes []Shape) (Shape, error) {
		index, ok := computeclass.Index(strings.ToLower(class))
		if !ok || index >= len(shapes) {
			return Shape{}, computeclass.UnsupportedError(class)
		}
		return shapes[index], nil
	})
}

// ResolvePinned resolves an explicit flavor/image pair. A pin is authoritative:
// an unavailable pinned allocation fails closed and never falls back to alias
// or class selection.
func (c *Client) ResolvePinned(ctx context.Context, flavorID, imageID string) (Shape, string, []string, error) {
	if !ValidAllocationID(flavorID) || !ValidAllocationID(imageID) {
		return Shape{}, "", nil, fmt.Errorf("invalid pinned compute allocation IDs")
	}
	return c.resolveShape(ctx, "", imageID, func(shapes []Shape) (Shape, error) {
		for _, shape := range shapes {
			if shape.ID == flavorID {
				return shape, nil
			}
		}
		return Shape{}, fmt.Errorf("pinned compute flavor %q is unavailable", flavorID)
	})
}

// ResolveSize reads the live catalog and selects a shape meeting every target.
// Callers must show and authorize the returned allocation, not the target.
func (c *Client) ResolveSize(ctx context.Context, vcpus, memoryMiB, diskGiB int, imageAlias string) (Shape, string, []string, error) {
	return c.resolveSize(ctx, vcpus, memoryMiB, diskGiB, imageAlias, "")
}

// ResolveSizePinned selects a size against the live catalog without needing
// any alias to exist. A missing or inactive image is never substituted.
func (c *Client) ResolveSizePinned(ctx context.Context, vcpus, memoryMiB, diskGiB int, imageID string) (Shape, string, []string, error) {
	if !ValidAllocationID(imageID) {
		return Shape{}, "", nil, fmt.Errorf("invalid pinned compute image ID")
	}
	return c.resolveSize(ctx, vcpus, memoryMiB, diskGiB, "", imageID)
}

func (c *Client) resolveSize(ctx context.Context, vcpus, memoryMiB, diskGiB int, imageAlias, imageID string) (Shape, string, []string, error) {
	if vcpus < 1 || memoryMiB < 1 || diskGiB < 1 {
		return Shape{}, "", nil, fmt.Errorf("positive compute dimensions are required")
	}
	// Share only overlapping reads for the exact same shape and image on
	// this provider client. No catalog entry survives the in-flight request.
	if err := ctx.Err(); err != nil {
		return Shape{}, "", nil, err
	}
	type selection struct {
		shape    Shape
		image    string
		networks []string
	}
	key := fmt.Sprintf("%d/%d/%d/%q/%q", vcpus, memoryMiB, diskGiB, imageAlias, imageID)
	result := c.lookups.DoChan(key, func() (any, error) {
		// A cancelled caller must not abort another admission's lookup.
		lookup, stop := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer stop()
		shape, image, networks, err := c.resolveShape(lookup, imageAlias, imageID, func(shapes []Shape) (Shape, error) {
			for _, shape := range shapes {
				if shape.VCPU >= vcpus && shape.Memory >= memoryMiB && shape.GB >= diskGiB {
					return shape, nil
				}
			}
			return Shape{}, fmt.Errorf("no available VM meets the requested CPU, memory, and disk targets")
		})
		return selection{shape, image, networks}, err
	})
	select {
	case <-ctx.Done():
		return Shape{}, "", nil, ctx.Err()
	case r := <-result:
		if r.Err != nil {
			return Shape{}, "", nil, r.Err
		}
		v := r.Val.(selection)
		return v.shape, v.image, append([]string(nil), v.networks...), nil
	}
}

func (c *Client) resolveShape(ctx context.Context, imageAlias, pinnedImageID string, selectShape func([]Shape) (Shape, error)) (Shape, string, []string, error) {
	s, err := c.authenticate(ctx)
	if err != nil {
		return Shape{}, "", nil, err
	}
	var fs flavorList
	var nets struct {
		Networks []network `json:"networks"`
	}
	var imageID string
	group, lookups := errgroup.WithContext(ctx)
	group.Go(func() error { return c.get(lookups, s.ComputeURL+"/flavors/detail", &fs) })
	group.Go(func() error { return c.get(lookups, s.NetworkURL+"/v2.0/networks", &nets) })
	group.Go(func() error {
		if pinnedImageID == "" {
			resolved, err := c.resolveImageAlias(lookups, s, imageAlias)
			imageID = resolved
			return err
		}
		var out image
		if err := c.get(lookups, s.ImageURL+"/v2/images/"+pinnedImageID, &out); err != nil {
			return err
		}
		if out.ID != pinnedImageID || out.Status != "active" {
			return fmt.Errorf("pinned compute image %q is unavailable", pinnedImageID)
		}
		imageID = out.ID
		return nil
	})
	if err := group.Wait(); err != nil {
		return Shape{}, "", nil, err
	}
	shapes := fs.shapes()
	sort.Slice(shapes, func(i, j int) bool {
		if shapes[i].Memory != shapes[j].Memory {
			return shapes[i].Memory < shapes[j].Memory
		}
		if shapes[i].VCPU != shapes[j].VCPU {
			return shapes[i].VCPU < shapes[j].VCPU
		}
		if shapes[i].GB != shapes[j].GB {
			return shapes[i].GB < shapes[j].GB
		}
		return shapes[i].ID < shapes[j].ID
	})
	shape, err := selectShape(shapes)
	if err != nil {
		return Shape{}, "", nil, err
	}
	sort.Slice(nets.Networks, func(i, j int) bool { return nets.Networks[i].Name < nets.Networks[j].Name })
	networkIDs := make([]string, 0, len(nets.Networks))
	for _, n := range nets.Networks {
		lower := strings.ToLower(n.Name)
		if n.External && n.Status == "ACTIVE" && !strings.Contains(lower, "reserve") && !strings.Contains(lower, "notworking") && !strings.Contains(lower, "ipv6") {
			networkIDs = append(networkIDs, n.ID)
		}
	}
	if len(networkIDs) == 0 {
		return Shape{}, "", nil, fmt.Errorf("no usable compute network")
	}
	return shape, imageID, networkIDs, nil
}

// resolveImageAlias maps a catalog alias to one active image. Exact normalized
// names win over substring matches; multiple candidates at the chosen tier are
// rejected instead of picking whichever the provider happened to list first.
func (c *Client) resolveImageAlias(ctx context.Context, s session, imageAlias string) (string, error) {
	var imgs struct {
		Images []image `json:"images"`
	}
	if err := c.get(ctx, s.ImageURL+"/v2/images?limit=100", &imgs); err != nil {
		return "", err
	}
	want := normalizeImage(imageAlias)
	if want == "" {
		return "", fmt.Errorf("unsupported compute image %q", imageAlias)
	}
	var exact, partial []image
	for _, img := range imgs.Images {
		n := strings.ToLower(img.Name)
		if img.Status != "active" || strings.HasPrefix(n, "old_") {
			continue
		}
		norm := normalizeImage(n)
		switch {
		case norm == want:
			exact = append(exact, img)
		case strings.Contains(norm, want):
			partial = append(partial, img)
		}
	}
	candidates := exact
	if len(candidates) == 0 {
		candidates = partial
	}
	switch len(candidates) {
	case 0:
		return "", fmt.Errorf("unsupported compute image %q", imageAlias)
	case 1:
		return candidates[0].ID, nil
	default:
		return "", fmt.Errorf("compute image alias %q matches %d active images", imageAlias, len(candidates))
	}
}

// ResolveImageID validates a pinned image: it must exist and be usable.
func (c *Client) ResolveImageID(ctx context.Context, imageID string) error {
	s, err := c.authenticate(ctx)
	if err != nil {
		return err
	}
	var out image
	if err := c.get(ctx, s.ImageURL+"/v2/images/"+imageID, &out); err != nil {
		return err
	}
	if out.Status != "active" {
		return fmt.Errorf("compute image %s is %q, not active", imageID, out.Status)
	}
	return nil
}

// CreateImage snapshots a server into a private image and returns its id.
func (c *Client) CreateImage(ctx context.Context, serverID, name string, metadata map[string]string) (string, error) {
	s, err := c.authenticate(ctx)
	if err != nil {
		return "", err
	}
	payload := map[string]any{"createImage": map[string]any{"name": name, "metadata": metadata}}
	b, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.ComputeURL+"/servers/"+serverID+"/action", bytes.NewReader(b))
	if err != nil {
		return "", privateTransportError(http.MethodPost, err)
	}
	req.Header.Set("X-Auth-Token", s.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", privateTransportError(http.MethodPost, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return "", &HTTPError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(body))}
	}
	var out struct {
		ImageID string `json:"image_id"`
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxProviderJSONBody+1))
	_ = json.Unmarshal(body, &out)
	if out.ImageID != "" {
		return out.ImageID, nil
	}
	// Older nova returns the image only through the Location header.
	location := resp.Header.Get("Location")
	if idx := strings.LastIndex(location, "/"); idx >= 0 && idx+1 < len(location) {
		return location[idx+1:], nil
	}
	return "", fmt.Errorf("compute image creation returned no image id")
}

// ImageStatus reports a glance image's status (active, saving, queued, ...).
func (c *Client) ImageStatus(ctx context.Context, imageID string) (string, error) {
	s, err := c.authenticate(ctx)
	if err != nil {
		return "", err
	}
	var out image
	if err := c.get(ctx, s.ImageURL+"/v2/images/"+imageID, &out); err != nil {
		return "", err
	}
	return out.Status, nil
}

// DeleteImage removes a private image (used for build cleanup).
func (c *Client) DeleteImage(ctx context.Context, imageID string) error {
	s, err := c.authenticate(ctx)
	if err != nil {
		return err
	}
	return c.request(ctx, http.MethodDelete, s.ImageURL+"/v2/images/"+imageID, nil, nil)
}

func normalizeImage(value string) string {
	return strings.NewReplacer("-", "", ".", "", "_", "", "amd64", "").Replace(strings.ToLower(value))
}

func (c *Client) Create(ctx context.Context, name, sandbox, flavorID, imageID, networkID, userData string) (Server, error) {
	return c.CreateManaged(ctx, ManagedServerRequest{Name: name, Sandbox: sandbox, FlavorID: flavorID, ImageID: imageID, NetworkID: networkID, UserData: userData})
}

func (c *Client) CreateManaged(ctx context.Context, input ManagedServerRequest) (Server, error) {
	if err := ValidateUserData(input.UserData); err != nil {
		return Server{}, err
	}
	s, err := c.authenticate(ctx)
	if err != nil {
		return Server{}, err
	}
	metadata := map[string]string{"canter.sandbox": input.Sandbox, "canter.managed": "true"}
	if input.OperationID != "" {
		metadata["canter.operation"] = input.OperationID
		metadata["canter.resource"] = input.Name
	}
	server := map[string]any{
		"name": input.Name, "flavorRef": input.FlavorID, "imageRef": input.ImageID,
		"networks":  []map[string]string{{"uuid": input.NetworkID}},
		"metadata":  metadata,
		"user_data": base64.StdEncoding.EncodeToString([]byte(input.UserData)),
	}
	if input.ConfigDrive {
		server["config_drive"] = true
		id, err := c.sandboxBootGroup(ctx, s)
		if err != nil {
			return Server{}, err
		}
		if id != "" {
			server["security_groups"] = []map[string]string{{"name": id}}
		}
	}
	payload := map[string]any{"server": server}
	var out struct {
		Server Server `json:"server"`
	}
	if err := c.request(ctx, http.MethodPost, s.ComputeURL+"/servers", payload, &out); err != nil {
		return Server{}, err
	}
	return out.Server, nil
}

// FindManagedServers returns exact matches for a durable Canter creation
// intent. Provider name filters are not assumed to be exact, so the response
// is filtered again locally, including all managed metadata.
func (c *Client) FindManagedServers(ctx context.Context, sandbox, operationID, name string) ([]Server, error) {
	s, err := c.authenticate(ctx)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set("name", name)
	var out struct {
		Servers []Server `json:"servers"`
	}
	if err := c.get(ctx, s.ComputeURL+"/servers/detail?"+query.Encode(), &out); err != nil {
		return nil, err
	}
	matches := make([]Server, 0, len(out.Servers))
	for _, server := range out.Servers {
		if server.Name != name || server.Metadata["canter.managed"] != "true" || server.Metadata["canter.sandbox"] != sandbox || server.Metadata["canter.operation"] != operationID || server.Metadata["canter.resource"] != name {
			continue
		}
		matches = append(matches, server)
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].ID < matches[j].ID })
	return matches, nil
}

func (c *Client) Server(ctx context.Context, id string) (Server, error) {
	s, err := c.authenticate(ctx)
	if err != nil {
		return Server{}, err
	}
	var out struct {
		Server Server `json:"server"`
	}
	err = c.get(ctx, s.ComputeURL+"/servers/"+id, &out)
	return out.Server, err
}

func (c *Client) WaitActive(ctx context.Context, id string) (Server, error) {
	// One slow or rate-limited poll must not kill an allocation. Transient
	// failures back off 2s→4s→8s (cap 10s) and reset on the next success.
	delay := 2 * time.Second
	var lastTransient error
	for {
		server, err := c.Server(ctx, id)
		if err != nil {
			if !transientServerError(err) {
				return Server{}, err
			}
			lastTransient = err
			select {
			case <-ctx.Done():
				return Server{}, fmt.Errorf("wait for compute %s: %w", id, lastTransient)
			case <-time.After(delay):
			}
			if delay < 10*time.Second {
				delay *= 2
				if delay > 10*time.Second {
					delay = 10 * time.Second
				}
			}
			continue
		}
		delay = 2 * time.Second
		switch server.Status {
		case "ACTIVE":
			return server, nil
		case "ERROR":
			if server.Fault != nil {
				return Server{}, fmt.Errorf("compute resource entered ERROR state: code=%d message=%s", server.Fault.Code, strings.TrimSpace(server.Fault.Message))
			}
			return Server{}, fmt.Errorf("compute resource entered ERROR state without a fault message")
		}
		select {
		case <-ctx.Done():
			return Server{}, ctx.Err()
		case <-time.After(delay):
		}
	}
}

// transientServerError classifies poll failures that an in-flight boot can
// outlive: transport errors (timeouts included), 429, and 5xx. Everything
// else (404, other 4xx) is definitive and ends the wait immediately.
func transientServerError(err error) bool {
	var transport *TransportError
	if errors.As(err, &transport) {
		return true
	}
	var responseErr *HTTPError
	if errors.As(err, &responseErr) {
		return responseErr.StatusCode == http.StatusTooManyRequests || responseErr.StatusCode >= 500
	}
	return false
}

func IsNetworkExhausted(err error) bool {
	var responseErr *HTTPError
	return errors.As(err, &responseErr) && strings.Contains(strings.ToLower(responseErr.Body), "no fixed ip addresses available")
}

func (c *Client) Delete(ctx context.Context, id string) error {
	s, err := c.authenticate(ctx)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, s.ComputeURL+"/servers/"+id, nil)
	if err != nil {
		return privateTransportError(http.MethodDelete, err)
	}
	req.Header.Set("X-Auth-Token", s.Token)
	resp, err := c.http.Do(req)
	if err != nil {
		return privateTransportError(http.MethodDelete, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusNotFound {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
		return &HTTPError{StatusCode: resp.StatusCode}
	}
	return nil
}

type networkPort struct {
	ID             string   `json:"id"`
	SecurityGroups []string `json:"security_groups"`
}

type securityRule struct {
	ID        string `json:"id"`
	Direction string `json:"direction"`
	Protocol  string `json:"protocol"`
	Min       int    `json:"port_range_min"`
	Max       int    `json:"port_range_max"`
}

type securityGroup struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Rules       []securityRule `json:"security_group_rules"`
}

func (c *Client) ExposeTCP(ctx context.Context, serverID, name string, portNumber int) (SecurityPolicy, error) {
	ownershipDigest := sha256.Sum256([]byte(serverID + "\x00" + name))
	return c.ExposeManagedTCP(ctx, ManagedTCPExposureRequest{ServerID: serverID, Name: name, Ownership: fmt.Sprintf("legacy-sha256:%x", ownershipDigest[:]), Port: portNumber})
}

// PrepareManagedTCP builds only a new, detached policy. Never add rules to
// an existing group before boot proof, even after an ambiguous create.
func (c *Client) PrepareManagedTCP(ctx context.Context, input ManagedTCPExposureRequest) (SecurityPolicy, error) {
	return c.ensureManagedTCP(ctx, input, true)
}

func (c *Client) ExposeManagedTCP(ctx context.Context, input ManagedTCPExposureRequest) (SecurityPolicy, error) {
	return c.ensureManagedTCP(ctx, input, false)
}

func (c *Client) ensureManagedTCP(ctx context.Context, input ManagedTCPExposureRequest, prepareOnly bool) (SecurityPolicy, error) {
	serverID, name, portNumber := input.ServerID, input.Name, input.Port
	if portNumber < 1 || portNumber > 65535 {
		return SecurityPolicy{}, fmt.Errorf("invalid TCP port")
	}
	if strings.TrimSpace(name) == "" || strings.TrimSpace(input.Ownership) == "" {
		return SecurityPolicy{}, fmt.Errorf("managed TCP exposure requires name and ownership")
	}
	description := managedPolicyDescription(input.Ownership)
	s, err := c.authenticate(ctx)
	if err != nil {
		if prepareOnly {
			return SecurityPolicy{}, nil
		}
		return SecurityPolicy{}, err
	}
	var port networkPort
	var groups []securityGroup
	checks, lookup := errgroup.WithContext(ctx)
	checks.Go(func() error {
		found, err := c.findServerPort(lookup, s, serverID)
		port = found
		return err
	})
	checks.Go(func() error {
		found, err := c.findSecurityGroups(lookup, s, name, description)
		groups = found
		return err
	})
	if err := checks.Wait(); err != nil {
		// Read-only preflight failed. Let the normal post-proof path
		// retry from scratch. No remote mutation has been attempted.
		if prepareOnly {
			return SecurityPolicy{}, nil
		}
		return SecurityPolicy{}, err
	}
	if len(groups) > 1 {
		return SecurityPolicy{}, &DuplicateManagedResourceError{Kind: "network policy", Identity: name, Count: len(groups)}
	}
	if expected := input.Prepared; expected != nil && (expected.Port != portNumber || expected.PortID != port.ID || len(groups) != 1 || groups[0].ID != expected.ID) {
		return SecurityPolicy{}, &AmbiguousManagedResourceError{Kind: "prepared network policy", Identity: name, Cause: fmt.Errorf("policy or port changed before attachment")}
	}
	var group securityGroup
	created := false
	if len(groups) == 1 {
		group = groups[0]
	} else {
		group, err = c.createSecurityGroup(ctx, s, name, description)
		created = err == nil && group.ID != ""
		if !created {
			reconciled, lookupErr := c.findSecurityGroups(ctx, s, name, description)
			if lookupErr != nil {
				return SecurityPolicy{}, fmt.Errorf("create network policy failed (%v) and reconciliation failed: %w", err, lookupErr)
			}
			switch len(reconciled) {
			case 0:
				if err != nil {
					return SecurityPolicy{}, &AmbiguousManagedResourceError{Kind: "network policy", Identity: name, Cause: err}
				}
				return SecurityPolicy{}, fmt.Errorf("provider returned an empty network policy")
			case 1:
				group = reconciled[0]
			default:
				return SecurityPolicy{}, &DuplicateManagedResourceError{Kind: "network policy", Identity: name, Count: len(reconciled)}
			}
		}
	}
	if prepareOnly && (!created || containsString(port.SecurityGroups, group.ID)) {
		return SecurityPolicy{ID: group.ID, PortID: port.ID, Port: portNumber}, nil
	}
	rules := matchingTCPRules(group, portNumber)
	if len(rules) > 1 {
		return SecurityPolicy{}, &DuplicateManagedResourceError{Kind: "network policy rule", Identity: fmt.Sprintf("%s:tcp/%d", name, portNumber), Count: len(rules)}
	}
	if expected := input.Prepared; expected != nil && expected.RuleID != "" && (len(rules) != 1 || rules[0].ID != expected.RuleID) {
		return SecurityPolicy{}, &AmbiguousManagedResourceError{Kind: "prepared network policy rule", Identity: name, Cause: fmt.Errorf("rule changed before attachment")}
	}
	ruleID := ""
	if len(rules) == 1 {
		ruleID = rules[0].ID
	} else {
		ruleID, err = c.createTCPRule(ctx, s, group.ID, portNumber)
		if err != nil || ruleID == "" {
			reconciled, lookupErr := c.findSecurityGroups(ctx, s, name, description)
			if lookupErr != nil {
				return SecurityPolicy{}, fmt.Errorf("create network policy rule failed (%v) and reconciliation failed: %w", err, lookupErr)
			}
			if len(reconciled) > 1 {
				return SecurityPolicy{}, &DuplicateManagedResourceError{Kind: "network policy", Identity: name, Count: len(reconciled)}
			}
			if len(reconciled) == 1 {
				rules = matchingTCPRules(reconciled[0], portNumber)
			}
			switch len(rules) {
			case 0:
				if err != nil {
					return SecurityPolicy{}, &AmbiguousManagedResourceError{Kind: "network policy rule", Identity: fmt.Sprintf("%s:tcp/%d", name, portNumber), Cause: err}
				}
				return SecurityPolicy{}, fmt.Errorf("provider returned an empty network policy rule")
			case 1:
				ruleID = rules[0].ID
			default:
				return SecurityPolicy{}, &DuplicateManagedResourceError{Kind: "network policy rule", Identity: fmt.Sprintf("%s:tcp/%d", name, portNumber), Count: len(rules)}
			}
		}
	}
	if !prepareOnly && !containsString(port.SecurityGroups, group.ID) {
		attached := append(append([]string(nil), port.SecurityGroups...), group.ID)
		payload := map[string]any{"port": map[string]any{"security_groups": attached}}
		attachErr := c.request(ctx, http.MethodPut, s.NetworkURL+"/v2.0/ports/"+port.ID, payload, nil)
		if attachErr != nil {
			reconciled, lookupErr := c.findServerPort(ctx, s, serverID)
			if lookupErr != nil {
				return SecurityPolicy{}, fmt.Errorf("attach network policy failed (%v) and reconciliation failed: %w", attachErr, lookupErr)
			}
			if !containsString(reconciled.SecurityGroups, group.ID) {
				return SecurityPolicy{}, &AmbiguousManagedResourceError{Kind: "network policy attachment", Identity: fmt.Sprintf("%s:%s", serverID, name), Cause: attachErr}
			}
			port = reconciled
		}
	}
	return SecurityPolicy{ID: group.ID, PortID: port.ID, RuleID: ruleID, Port: portNumber}, nil
}

// FindManagedTCPExposure is deliberately lookup-only. It is used after a
// persisted in-flight exposure intent: a complete exact policy is recovered,
// while absence or partial provider state is reported without issuing another
// create or attachment mutation.
func (c *Client) FindManagedTCPExposure(ctx context.Context, input ManagedTCPExposureRequest) (SecurityPolicy, bool, error) {
	if input.Port < 1 || input.Port > 65535 || strings.TrimSpace(input.Name) == "" || strings.TrimSpace(input.Ownership) == "" {
		return SecurityPolicy{}, false, fmt.Errorf("managed TCP exposure requires valid name, ownership, and port")
	}
	s, err := c.authenticate(ctx)
	if err != nil {
		return SecurityPolicy{}, false, err
	}
	description := managedPolicyDescription(input.Ownership)
	groups, err := c.findSecurityGroups(ctx, s, input.Name, description)
	if err != nil {
		return SecurityPolicy{}, false, err
	}
	switch len(groups) {
	case 0:
		return SecurityPolicy{}, false, nil
	case 1:
	default:
		return SecurityPolicy{}, false, &DuplicateManagedResourceError{Kind: "network policy", Identity: input.Name, Count: len(groups)}
	}
	rules := matchingTCPRules(groups[0], input.Port)
	if len(rules) > 1 {
		return SecurityPolicy{}, false, &DuplicateManagedResourceError{Kind: "network policy rule", Identity: fmt.Sprintf("%s:tcp/%d", input.Name, input.Port), Count: len(rules)}
	}
	// A removed VM has no port. Only an existing owned policy needs an attachment check.
	port, err := c.findServerPort(ctx, s, input.ServerID)
	if err != nil {
		return SecurityPolicy{}, false, err
	}
	if len(rules) == 0 {
		return SecurityPolicy{}, false, &AmbiguousManagedResourceError{Kind: "network policy", Identity: input.Name, Cause: fmt.Errorf("owned policy exists without the intended rule"), OwnedPolicy: &SecurityPolicy{ID: groups[0].ID, PortID: port.ID, Port: input.Port}}
	}
	if !containsString(port.SecurityGroups, groups[0].ID) {
		return SecurityPolicy{}, false, &AmbiguousManagedResourceError{Kind: "network policy attachment", Identity: fmt.Sprintf("%s:%s", input.ServerID, input.Name), Cause: fmt.Errorf("owned policy exists but is not attached"), OwnedPolicy: &SecurityPolicy{ID: groups[0].ID, PortID: port.ID, RuleID: rules[0].ID, Port: input.Port}}
	}
	return SecurityPolicy{ID: groups[0].ID, PortID: port.ID, RuleID: rules[0].ID, Port: input.Port}, true, nil
}

func (c *Client) findServerPort(ctx context.Context, s session, serverID string) (networkPort, error) {
	var out struct {
		Ports []networkPort `json:"ports"`
	}
	if err := c.get(ctx, s.NetworkURL+"/v2.0/ports?device_id="+url.QueryEscape(serverID), &out); err != nil {
		return networkPort{}, err
	}
	if len(out.Ports) != 1 {
		return networkPort{}, fmt.Errorf("expected one compute network port, found %d", len(out.Ports))
	}
	return out.Ports[0], nil
}

func (c *Client) findSecurityGroups(ctx context.Context, s session, name, description string) ([]securityGroup, error) {
	var out struct {
		SecurityGroups []securityGroup `json:"security_groups"`
	}
	query := url.Values{}
	query.Set("name", name)
	if err := c.get(ctx, s.NetworkURL+"/v2.0/security-groups?"+query.Encode(), &out); err != nil {
		return nil, err
	}
	groups := make([]securityGroup, 0, len(out.SecurityGroups))
	for _, group := range out.SecurityGroups {
		if group.Name == name && group.Description == description {
			groups = append(groups, group)
		}
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].ID < groups[j].ID })
	return groups, nil
}

func (c *Client) createSecurityGroup(ctx context.Context, s session, name, description string) (securityGroup, error) {
	var created struct {
		SecurityGroup securityGroup `json:"security_group"`
	}
	payload := map[string]any{"security_group": map[string]string{"name": name, "description": description}}
	err := c.request(ctx, http.MethodPost, s.NetworkURL+"/v2.0/security-groups", payload, &created)
	return created.SecurityGroup, err
}

func managedPolicyDescription(ownership string) string {
	return "Canter-managed public endpoint policy; owner=" + ownership
}

func (c *Client) createTCPRule(ctx context.Context, s session, groupID string, portNumber int) (string, error) {
	var created struct {
		SecurityGroupRule securityRule `json:"security_group_rule"`
	}
	payload := map[string]any{"security_group_rule": map[string]any{"security_group_id": groupID, "direction": "ingress", "ethertype": "IPv4", "protocol": "tcp", "port_range_min": portNumber, "port_range_max": portNumber, "remote_ip_prefix": "0.0.0.0/0"}}
	err := c.request(ctx, http.MethodPost, s.NetworkURL+"/v2.0/security-group-rules", payload, &created)
	return created.SecurityGroupRule.ID, err
}

func matchingTCPRules(group securityGroup, port int) []securityRule {
	rules := make([]securityRule, 0, len(group.Rules))
	for _, rule := range group.Rules {
		if rule.Direction == "ingress" && rule.Protocol == "tcp" && rule.Min == port && rule.Max == port {
			rules = append(rules, rule)
		}
	}
	return rules
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func (c *Client) DeleteSecurityPolicy(ctx context.Context, id string) error {
	s, err := c.authenticate(ctx)
	if err != nil {
		return err
	}
	var last error
	for attempt := 0; attempt < 20; attempt++ {
		last = c.request(ctx, http.MethodDelete, s.NetworkURL+"/v2.0/security-groups/"+id, nil, nil)
		if last == nil || isHTTPStatus(last, http.StatusNotFound) {
			return nil
		}
		if !isHTTPStatus(last, http.StatusConflict) {
			return last
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return last
}

type flavorList struct {
	Flavors []struct {
		ID, Name         string
		VCPUs, RAM, Disk int
	} `json:"flavors"`
}

func (f flavorList) shapes() []Shape {
	out := make([]Shape, 0, len(f.Flavors))
	for _, x := range f.Flavors {
		out = append(out, Shape{ID: x.ID, Name: x.Name, VCPU: x.VCPUs, Memory: x.RAM, GB: x.Disk})
	}
	return out
}

type image struct{ ID, Name, Status string }
type network struct {
	ID, Name, Status string
	External         bool `json:"router:external"`
}

func (c *Client) authenticate(ctx context.Context) (session, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.session.Token != "" && time.Until(c.session.Expires) > time.Minute {
		return c.session, nil
	}
	payload := map[string]any{"auth": map[string]any{
		"identity": map[string]any{"methods": []string{"password"}, "password": map[string]any{"user": map[string]any{"name": c.config.Username, "domain": map[string]string{"id": "default"}, "password": c.config.Password}}},
		"scope":    map[string]any{"project": map[string]any{"name": c.config.ProjectName, "domain": map[string]string{"id": c.config.ProjectDomainID}}},
	}}
	b, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.config.AuthURL, "/")+"/v3/auth/tokens", bytes.NewReader(b))
	if err != nil {
		return session{}, privateTransportError(http.MethodPost, err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return session{}, privateTransportError(http.MethodPost, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		return session{}, fmt.Errorf("compute authentication failed with HTTP %d", resp.StatusCode)
	}
	var body struct {
		Token struct {
			ExpiresAt time.Time `json:"expires_at"`
			Project   struct {
				ID string `json:"id"`
			} `json:"project"`
			Catalog []struct {
				Type      string
				Endpoints []struct{ Interface, Region, URL string }
			}
		} `json:"token"`
	}
	if err := decodeProviderJSON(resp.Body, &body); err != nil {
		return session{}, err
	}
	s := session{Token: resp.Header.Get("X-Subject-Token"), Expires: body.Token.ExpiresAt, ProjectID: body.Token.Project.ID}
	for _, svc := range body.Token.Catalog {
		for _, ep := range svc.Endpoints {
			if ep.Interface != "public" || ep.Region != c.config.Region || !validProviderURL(ep.URL) {
				continue
			}
			switch svc.Type {
			case "compute":
				s.ComputeURL = strings.TrimRight(ep.URL, "/")
			case "image":
				s.ImageURL = strings.TrimRight(ep.URL, "/")
			case "network":
				s.NetworkURL = strings.TrimRight(ep.URL, "/")
			}
		}
	}
	if s.Token == "" || s.ComputeURL == "" || s.ImageURL == "" || s.NetworkURL == "" {
		return session{}, fmt.Errorf("compute service catalog is incomplete")
	}
	c.session = s
	return s, nil
}

func (c *Client) get(ctx context.Context, url string, target any) error {
	return c.request(ctx, http.MethodGet, url, nil, target)
}
func (c *Client) request(ctx context.Context, method, url string, payload, target any) error {
	s, err := c.authenticate(ctx)
	if err != nil {
		return err
	}
	var body io.Reader
	if payload != nil {
		b, e := json.Marshal(payload)
		if e != nil {
			return e
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return privateTransportError(method, err)
	}
	req.Header.Set("X-Auth-Token", s.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return privateTransportError(method, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return &HTTPError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(b))}
	}
	if target == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	return decodeProviderJSON(resp.Body, target)
}

func decodeProviderJSON(body io.Reader, target any) error {
	data, err := io.ReadAll(io.LimitReader(body, maxProviderJSONBody+1))
	if err != nil {
		return err
	}
	if len(data) > maxProviderJSONBody {
		return fmt.Errorf("compute response exceeded size limit")
	}
	return json.Unmarshal(data, target)
}

// ServerShape resolves the allocated server's actual flavor, never its class ordinal.
func (c *Client) ServerShape(ctx context.Context, id string) (Shape, error) {
	s, err := c.authenticate(ctx)
	if err != nil {
		return Shape{}, err
	}
	var out struct {
		Server struct {
			Flavor struct {
				ID     string `json:"id"`
				VCPU   int    `json:"vcpus"`
				Memory int    `json:"ram"`
			} `json:"flavor"`
		} `json:"server"`
	}
	if err := c.get(ctx, s.ComputeURL+"/servers/"+id, &out); err != nil {
		return Shape{}, err
	}
	f := out.Server.Flavor
	if f.VCPU > 0 && f.Memory > 0 {
		return Shape{ID: f.ID, VCPU: f.VCPU, Memory: f.Memory}, nil
	}
	if f.ID == "" {
		return Shape{}, fmt.Errorf("server flavor missing")
	}
	var detail struct {
		Flavor struct {
			VCPU   int `json:"vcpus"`
			Memory int `json:"ram"`
		} `json:"flavor"`
	}
	if err := c.get(ctx, s.ComputeURL+"/flavors/"+f.ID, &detail); err != nil {
		return Shape{}, err
	}
	return Shape{ID: f.ID, VCPU: detail.Flavor.VCPU, Memory: detail.Flavor.Memory}, nil
}
