package nodeclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/canter0/canter/internal/boundedio"
	"github.com/canter0/canter/internal/fileinput"
	"github.com/canter0/canter/sdk"
)

type Client struct {
	base      *url.URL
	tokenFile string
	http      *http.Client
}

type StatusError struct {
	Code int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("node gateway returned HTTP %d", e.Code)
}

func (e *StatusError) StatusCode() int { return e.Code }

func New(gatewayURL, tokenFile string) (*Client, error) {
	return newClient(gatewayURL, tokenFile, &http.Client{Timeout: 45 * time.Second})
}

func NewWithHTTPClient(gatewayURL, tokenFile string, httpClient *http.Client) (*Client, error) {
	return newClient(gatewayURL, tokenFile, httpClient)
}

func credentialHTTPClient(client *http.Client) *http.Client {
	clone := *client
	clone.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &clone
}

func newClient(gatewayURL, tokenFile string, httpClient *http.Client) (*Client, error) {
	u, err := url.Parse(strings.TrimSpace(gatewayURL))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("node gateway URL must be an absolute HTTPS URL")
	}
	if tokenFile == "" {
		return nil, fmt.Errorf("node token file is required")
	}
	if httpClient == nil {
		return nil, fmt.Errorf("HTTP client is required")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return &Client{base: u, tokenFile: tokenFile, http: credentialHTTPClient(httpClient)}, nil
}

func (c *Client) token() (string, error) {
	b, err := fileinput.ReadRegularNoFollow(c.tokenFile, 4096)
	if err != nil {
		return "", fmt.Errorf("read node credential: %w", err)
	}
	token := strings.TrimSpace(string(b))
	if !strings.HasPrefix(token, "cn_") {
		return "", fmt.Errorf("node credential has invalid format")
	}
	return token, nil
}

func (c *Client) endpoint(parts ...string) string {
	u := *c.base
	items := append([]string{u.Path, "v1", "node"}, parts...)
	u.Path = path.Join(items...)
	return u.String()
}

func (c *Client) request(ctx context.Context, method, endpoint string, body any, limit int64) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, err
	}
	token, err := c.token()
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := boundedio.ReadAll(resp.Body, resp.ContentLength, limit)
	if err == boundedio.ErrTooLarge {
		return nil, fmt.Errorf("node gateway response exceeds limit")
	}
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &StatusError{Code: resp.StatusCode}
	}
	return b, nil
}

func (c *Client) Snapshot(ctx context.Context) (sdk.NodeSnapshot, error) {
	b, err := c.request(ctx, http.MethodGet, c.endpoint("snapshot"), nil, 4<<20)
	var out sdk.NodeSnapshot
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	return out, err
}

func (c *Client) Watch(ctx context.Context, sinceETag string) (sdk.NodeSnapshot, string, bool, error) {
	u, err := url.Parse(c.endpoint("watch"))
	if err != nil {
		return sdk.NodeSnapshot{}, "", false, err
	}
	query := u.Query()
	if sinceETag != "" {
		query.Set("since", sinceETag)
	}
	u.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return sdk.NodeSnapshot{}, "", false, err
	}
	token, err := c.token()
	if err != nil {
		return sdk.NodeSnapshot{}, "", false, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.http.Do(req)
	if err != nil {
		return sdk.NodeSnapshot{}, "", false, err
	}
	defer resp.Body.Close()
	etag := strings.Trim(resp.Header.Get("ETag"), `"`)
	if resp.StatusCode == http.StatusNotModified {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
		if etag == "" {
			etag = sinceETag
		}
		return sdk.NodeSnapshot{}, etag, false, nil
	}
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
		return sdk.NodeSnapshot{}, "", false, &StatusError{Code: resp.StatusCode}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if err != nil {
		return sdk.NodeSnapshot{}, "", false, err
	}
	if len(b) > 4<<20 {
		return sdk.NodeSnapshot{}, "", false, fmt.Errorf("node gateway response exceeds limit")
	}
	var snapshot sdk.NodeSnapshot
	if err := json.Unmarshal(b, &snapshot); err != nil {
		return sdk.NodeSnapshot{}, "", false, err
	}
	if etag == "" {
		etag = snapshot.Generation
	}
	return snapshot, etag, true, nil
}

func (c *Client) Artifact(ctx context.Context, digest string) ([]byte, error) {
	return c.request(ctx, http.MethodGet, c.endpoint("artifacts", digest), nil, 512<<20)
}

func (c *Client) Manifest(ctx context.Context, digest string) ([]byte, error) {
	return c.request(ctx, http.MethodGet, c.endpoint("manifests", digest), nil, 16<<20)
}

func (c *Client) Blob(ctx context.Context, digest string) ([]byte, error) {
	return c.request(ctx, http.MethodGet, c.endpoint("blobs", digest), nil, 512<<20)
}

func (c *Client) PutObserved(ctx context.Context, observed sdk.ObservedRelease) error {
	_, err := c.request(ctx, http.MethodPut, c.endpoint("observed"), observed, 256<<10)
	return err
}

func (c *Client) AckControl(ctx context.Context, id string) error {
	_, err := c.request(ctx, http.MethodPut, c.endpoint("control-acks", id), nil, 256<<10)
	return err
}

func (c *Client) PutRuntimeActionResult(ctx context.Context, id string, result sdk.RuntimeActionResult) error {
	_, err := c.request(ctx, http.MethodPut, c.endpoint("runtime-actions", id, "result"), result, 256<<10)
	return err
}

type ExchangeResponse struct {
	NodeToken string    `json:"nodeToken"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func ExchangeEnrollment(ctx context.Context, gatewayURL, enrollmentID, enrollmentToken string, httpClient *http.Client) (ExchangeResponse, error) {
	u, err := url.Parse(strings.TrimSpace(gatewayURL))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return ExchangeResponse{}, fmt.Errorf("node gateway URL must be an absolute HTTPS URL")
	}
	if enrollmentID == "" || strings.ContainsAny(enrollmentID, "/\\?#") || enrollmentID == "." || enrollmentID == ".." {
		return ExchangeResponse{}, fmt.Errorf("node enrollment ID is invalid")
	}
	u.Path = path.Join(strings.TrimRight(u.Path, "/"), "v1", "node", "enrollments", enrollmentID, "exchange")
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	httpClient = credentialHTTPClient(httpClient)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), nil)
	if err != nil {
		return ExchangeResponse{}, err
	}
	req.Header.Set("Authorization", "Bearer "+enrollmentToken)
	resp, err := httpClient.Do(req)
	if err != nil {
		return ExchangeResponse{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ExchangeResponse{}, fmt.Errorf("node enrollment returned HTTP %d", resp.StatusCode)
	}
	var out ExchangeResponse
	b, err := io.ReadAll(io.LimitReader(resp.Body, (64<<10)+1))
	if err != nil {
		return out, err
	}
	if len(b) > 64<<10 {
		return out, fmt.Errorf("node enrollment response exceeds limit")
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return out, err
	}
	if !strings.HasPrefix(out.NodeToken, "cn_") {
		return out, fmt.Errorf("node enrollment returned invalid credential")
	}
	return out, nil
}
