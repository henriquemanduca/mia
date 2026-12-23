package pocketbase

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/henriquemanduca/mia/internal/domain"
)

const (
	// DefaultTimeout is the default HTTP request timeout.
	DefaultTimeout = 15 * time.Second
	// DefaultRefreshWindow is how close to expiry a config-stored JWT must be to trigger auto-refresh.
	DefaultRefreshWindow = 24 * time.Hour

	pbTimeLayout = "2006-01-02 15:04:05.000Z"
)

// Client communicates with an external PocketBase v0.23+ server over HTTP REST.
type Client struct {
	baseURL       string
	httpClient    *http.Client
	timeout       time.Duration
	token         string
	tokenSource   string // "env", "config", or "none"
	envEmail      string
	envPassword   string
	onTokenUpdate func(domain.AuthSession) error
	now           func() time.Time
	refreshWindow time.Duration
	batchDisabled atomic.Bool
}

// Option configures a Client during construction.
type Option func(*Client) error

// WithHTTPClient injects a custom *http.Client (useful for testing).
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) error {
		if hc == nil {
			return domain.NewUsageError("http client cannot be nil")
		}
		c.httpClient = hc
		return nil
	}
}

// WithTimeout sets the per-request HTTP timeout.
func WithTimeout(d time.Duration) Option {
	return func(c *Client) error {
		if d <= 0 {
			return domain.NewUsageError("timeout must be positive")
		}
		c.timeout = d
		return nil
	}
}

// WithToken sets the initial JWT token and its source ("env", "config", or "none").
func WithToken(token, source string) Option {
	return func(c *Client) error {
		c.token = strings.TrimSpace(token)
		if source == "" {
			if c.token != "" {
				source = "config"
			} else {
				source = "none"
			}
		}
		c.tokenSource = source
		return nil
	}
}

// WithEnvCredentials provides optional headless re-auth credentials from env vars.
func WithEnvCredentials(email, password string) Option {
	return func(c *Client) error {
		c.envEmail = strings.TrimSpace(email)
		c.envPassword = password
		return nil
	}
}

// WithTokenUpdater registers a callback invoked whenever a JWT is refreshed or re-issued.
func WithTokenUpdater(fn func(domain.AuthSession) error) Option {
	return func(c *Client) error {
		c.onTokenUpdate = fn
		return nil
	}
}

// WithClock overrides time.Now (useful for testing JWT expiry logic).
func WithClock(now func() time.Time) Option {
	return func(c *Client) error {
		if now == nil {
			return domain.NewUsageError("clock function cannot be nil")
		}
		c.now = now
		return nil
	}
}

// WithRefreshWindow sets how far before expiry a stored JWT triggers auto-refresh.
func WithRefreshWindow(d time.Duration) Option {
	return func(c *Client) error {
		if d < 0 {
			return domain.NewUsageError("refresh window cannot be negative")
		}
		c.refreshWindow = d
		return nil
	}
}

// NewClient creates and validates a PocketBase REST API client.
func NewClient(baseURL string, opts ...Option) (*Client, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmed == "" {
		return nil, domain.NewUsageError(
			"PocketBase URL is not configured",
			"pass --url <url>, set MIA_URL, or run 'mia auth login --url <url>'",
		)
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, domain.NewUsageError(
			fmt.Sprintf("invalid PocketBase URL %q", baseURL),
			"expected an http:// or https:// URL (e.g. https://pb.example.com)",
		)
	}

	c := &Client{
		baseURL:       trimmed,
		timeout:       DefaultTimeout,
		tokenSource:   "none",
		now:           time.Now,
		refreshWindow: DefaultRefreshWindow,
	}
	for _, opt := range opts {
		if opt == nil {
			continue
		}
		if err := opt(c); err != nil {
			return nil, err
		}
	}
	if c.httpClient == nil {
		c.httpClient = &http.Client{Timeout: c.timeout}
	}
	return c, nil
}

// BaseURL returns the normalized PocketBase server URL.
func (c *Client) BaseURL() string {
	return c.baseURL
}

// Token returns the currently held JWT token.
func (c *Client) Token() string {
	return c.token
}

// TokenSource returns "env", "config", or "none".
func (c *Client) TokenSource() string {
	return c.tokenSource
}

type authMode int

const (
	authModeNone authMode = iota + 1
	authModeLogin
	authModeUser
	authModeExplicitToken
)

type pbErrorResponse struct {
	Status  int                        `json:"status"`
	Message string                     `json:"message"`
	MFAID   string                     `json:"mfaId"`
	Data    map[string]json.RawMessage `json:"data"`
}

type pbFieldErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (c *Client) doJSON(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	reqBody any,
	respBody any,
	mode authMode,
	explicitToken string,
) error {
	return c.doJSONWithRetry(ctx, method, path, query, reqBody, respBody, mode, explicitToken, true)
}

func (c *Client) doRawJSONWithRetry(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	reqBody any,
	mode authMode,
	explicitToken string,
	allowReauth bool,
) (int, []byte, string, error) {
	fullURL := c.baseURL + path
	if len(query) > 0 {
		fullURL += "?" + query.Encode()
	}

	var bodyBytes []byte
	if reqBody != nil {
		var err error
		bodyBytes, err = json.Marshal(reqBody)
		if err != nil {
			return 0, nil, "", fmt.Errorf("marshal request body: %w", err)
		}
	}

	reqCtx := ctx
	var cancel context.CancelFunc
	if c.timeout > 0 {
		reqCtx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}

	var bodyReader io.Reader
	if bodyBytes != nil {
		bodyReader = bytes.NewReader(bodyBytes)
	}
	req, err := http.NewRequestWithContext(reqCtx, method, fullURL, bodyReader)
	if err != nil {
		return 0, nil, "", fmt.Errorf("build request %s %s: %w", method, path, err)
	}
	req.Header.Set("Accept", "application/json")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	switch mode {
	case authModeUser:
		if c.token != "" {
			req.Header.Set("Authorization", c.token)
		}
	case authModeExplicitToken:
		if explicitToken != "" {
			req.Header.Set("Authorization", explicitToken)
		}
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return 0, nil, "", ctx.Err()
		}
		return 0, nil, "", domain.NewNetworkError(
			fmt.Sprintf("request to %s failed: %v", c.baseURL, err),
			err,
			"verify the server is reachable and --url / MIA_URL is correct",
		)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, "", domain.NewNetworkError("failed to read response body", err)
	}

	if resp.StatusCode == http.StatusUnauthorized && mode == authModeUser && allowReauth && c.hasEnvCredentials() {
		if reauthErr := c.loginWithEnvCredentials(ctx); reauthErr == nil {
			return c.doRawJSONWithRetry(ctx, method, path, query, reqBody, mode, explicitToken, false)
		}
	}

	return resp.StatusCode, raw, resp.Header.Get("Retry-After"), nil
}

func (c *Client) doJSONWithRetry(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	reqBody any,
	respBody any,
	mode authMode,
	explicitToken string,
	allowReauth bool,
) error {
	status, raw, retryAfter, err := c.doRawJSONWithRetry(ctx, method, path, query, reqBody, mode, explicitToken, allowReauth)
	if err != nil {
		return err
	}

	if status < 200 || status >= 300 {
		return mapHTTPError(status, raw, mode, retryAfter)
	}

	if respBody == nil || status == http.StatusNoContent || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}

	if err := json.Unmarshal(raw, respBody); err != nil {
		return domain.NewNetworkError(fmt.Sprintf("invalid JSON response from server: %v", err), err)
	}
	return nil
}

func (c *Client) doMultipartWithRetry(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	bodyBytes []byte,
	contentType string,
	respBody any,
	mode authMode,
	explicitToken string,
	allowReauth bool,
) error {
	fullURL := c.baseURL + path
	if len(query) > 0 {
		fullURL += "?" + query.Encode()
	}

	reqCtx := ctx
	var cancel context.CancelFunc
	if c.timeout > 0 {
		reqCtx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(reqCtx, method, fullURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return fmt.Errorf("build request %s %s: %w", method, path, err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", contentType)

	switch mode {
	case authModeUser:
		if c.token != "" {
			req.Header.Set("Authorization", c.token)
		}
	case authModeExplicitToken:
		if explicitToken != "" {
			req.Header.Set("Authorization", explicitToken)
		}
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return ctx.Err()
		}
		return domain.NewNetworkError(
			fmt.Sprintf("request to %s failed: %v", c.baseURL, err),
			err,
			"verify the server is reachable and --url / MIA_URL is correct",
		)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return domain.NewNetworkError("failed to read response body", err)
	}

	if resp.StatusCode == http.StatusUnauthorized && mode == authModeUser && allowReauth && c.hasEnvCredentials() {
		if reauthErr := c.loginWithEnvCredentials(ctx); reauthErr == nil {
			return c.doMultipartWithRetry(ctx, method, path, query, bodyBytes, contentType, respBody, mode, explicitToken, false)
		}
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return mapHTTPError(resp.StatusCode, raw, mode, resp.Header.Get("Retry-After"))
	}

	if respBody == nil || resp.StatusCode == http.StatusNoContent || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, respBody); err != nil {
		return domain.NewNetworkError(fmt.Sprintf("invalid JSON response from server: %v", err), err)
	}
	return nil
}

func (c *Client) doStreamDownload(ctx context.Context, path string, query url.Values, dst io.Writer) error {
	fullURL := c.baseURL + path
	if len(query) > 0 {
		fullURL += "?" + query.Encode()
	}

	reqCtx := ctx
	var cancel context.CancelFunc
	if c.timeout > 0 {
		reqCtx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, fullURL, nil)
	if err != nil {
		return fmt.Errorf("build download request %s: %w", path, err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return ctx.Err()
		}
		return domain.NewNetworkError(
			fmt.Sprintf("download from %s failed: %v", c.baseURL, err),
			err,
			"verify the server is reachable and --url / MIA_URL is correct",
		)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, readErr := io.ReadAll(resp.Body)
		if readErr != nil {
			return domain.NewNetworkError("failed to read error response body", readErr)
		}
		return mapHTTPError(resp.StatusCode, raw, authModeUser, resp.Header.Get("Retry-After"))
	}

	if _, err := io.Copy(dst, resp.Body); err != nil {
		return domain.NewNetworkError(fmt.Sprintf("failed while streaming download: %v", err), err)
	}
	return nil
}

const maxErrorDataDepth = 8

func flattenPBErrorData(prefix string, raw map[string]json.RawMessage, parts *[]string, isUnique *bool, depth int) {
	if len(raw) == 0 || depth > maxErrorDataDepth {
		return
	}
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		fullKey := k
		if prefix != "" {
			fullKey = prefix + "." + k
		}
		val := bytes.TrimSpace(raw[k])
		if len(val) == 0 || bytes.Equal(val, []byte("null")) {
			continue
		}

		var detail pbFieldErrorDetail
		if err := json.Unmarshal(val, &detail); err == nil && (detail.Code != "" || detail.Message != "") {
			if detail.Code == "validation_not_unique" {
				*isUnique = true
			}
			if detail.Message != "" {
				*parts = append(*parts, fmt.Sprintf("%s: %s", fullKey, detail.Message))
			} else if detail.Code != "" {
				*parts = append(*parts, fmt.Sprintf("%s: %s", fullKey, detail.Code))
			}
			continue
		}

		if depth >= maxErrorDataDepth {
			continue
		}

		var nested map[string]json.RawMessage
		if err := json.Unmarshal(val, &nested); err == nil && len(nested) > 0 {
			flattenPBErrorData(fullKey, nested, parts, isUnique, depth+1)
			continue
		}

		var arr []json.RawMessage
		if err := json.Unmarshal(val, &arr); err == nil && len(arr) > 0 {
			indexed := make(map[string]json.RawMessage, len(arr))
			for i, item := range arr {
				indexed[fmt.Sprintf("%d", i)] = item
			}
			flattenPBErrorData(fullKey, indexed, parts, isUnique, depth+1)
			continue
		}

		var str string
		if err := json.Unmarshal(val, &str); err == nil && str != "" {
			*parts = append(*parts, fmt.Sprintf("%s: %s", fullKey, str))
		}
	}
}

func mapHTTPError(status int, raw []byte, mode authMode, retryAfter string) error {
	var pbErr pbErrorResponse
	_ = json.Unmarshal(raw, &pbErr)

	msg := strings.TrimSpace(pbErr.Message)
	if msg == "" {
		msg = fmt.Sprintf("HTTP %d %s", status, http.StatusText(status))
	}

	switch status {
	case http.StatusUnauthorized:
		if strings.TrimSpace(pbErr.MFAID) != "" {
			return domain.NewAuthError(
				"multi-factor authentication (MFA) is required by this collection",
				"disable MFA for this non-interactive account or use an impersonated token via MIA_TOKEN",
			)
		}
		if mode == authModeExplicitToken {
			return domain.NewAuthError(msg, "check superuser email and password")
		}
		return domain.NewAuthError(
			fmt.Sprintf("authentication failed: %s", msg),
			"run 'mia auth login' or set MIA_EMAIL and MIA_PASSWORD",
		)
	case http.StatusForbidden:
		if mode == authModeLogin {
			return domain.NewAuthError(
				fmt.Sprintf("authentication denied: %s", msg),
				"verify password auth is enabled and check Superuser IPs whitelist or collection authRule",
			)
		}
		if mode == authModeExplicitToken {
			return domain.NewAuthError(
				fmt.Sprintf("access denied: %s", msg),
				"verify superuser permissions and Superuser IPs whitelist in PocketBase settings",
			)
		}
		return domain.NewAuthError(
			fmt.Sprintf("access denied: %s", msg),
			"verify the authenticated account has access to this collection",
		)
	case http.StatusNotFound:
		return domain.NewNotFoundError(msg)
	case http.StatusBadRequest:
		var parts []string
		isUnique := false
		flattenPBErrorData("", pbErr.Data, &parts, &isUnique, 0)
		if mode == authModeLogin && len(parts) == 0 {
			return domain.NewAuthError(
				fmt.Sprintf("authentication failed: %s", msg),
				"check email and password",
			)
		}
		if len(parts) > 0 {
			msg = fmt.Sprintf("%s (%s)", msg, strings.Join(parts, "; "))
		}
		if isUnique {
			return domain.NewConflictError(msg)
		}
		return domain.NewUsageError(msg)
	case http.StatusTooManyRequests:
		hint := "wait briefly and retry, or adjust PocketBase rate limit rules"
		if ra := strings.TrimSpace(retryAfter); ra != "" {
			hint = fmt.Sprintf("retry after %s; %s", ra, hint)
		}
		return &domain.AppError{
			ExitCode: domain.ExitNetwork,
			Code:     "rate_limited",
			Message:  fmt.Sprintf("rate limit exceeded: %s", msg),
			Hint:     hint,
		}
	default:
		if status >= 500 {
			return domain.NewNetworkError(fmt.Sprintf("server error (%d): %s", status, msg), nil)
		}
		return &domain.AppError{
			ExitCode: domain.ExitError,
			Code:     fmt.Sprintf("http_%d", status),
			Message:  msg,
		}
	}
}

// NormalizeTimestamp converts PocketBase timestamps to canonical RFC3339 UTC strings.
func NormalizeTimestamp(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	for _, layout := range []string{pbTimeLayout, time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05Z"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return s
}

func (c *Client) hasEnvCredentials() bool {
	return c.envEmail != "" && c.envPassword != ""
}
