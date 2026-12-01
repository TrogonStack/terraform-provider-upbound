package upbound

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"
)

const DefaultEndpoint = "https://api.upbound.io"
const maximumResponseSize = 16 << 20

type Config struct {
	Token      string
	Endpoint   string
	HTTPClient *http.Client
}

type Client struct {
	endpoint        string
	token           string
	identity        string
	http            *http.Client
	mu              sync.RWMutex
	session         string
	loginGate       chan struct{}
	membershipMu    sync.Mutex
	membershipLocks map[string]*organizationMembershipGate
}

type SuccessfulResponseError struct {
	StatusCode int
	Operation  string
}

func (e *SuccessfulResponseError) Error() string {
	return fmt.Sprintf("upbound %s response was invalid after HTTP %d", e.Operation, e.StatusCode)
}

type APIError struct {
	StatusCode       int
	Operation        string
	teamLimitReached bool
}

func (e *APIError) Error() string {
	message := fmt.Sprintf("upbound %s failed (HTTP %d)", e.Operation, e.StatusCode)
	if e.teamLimitReached {
		message += ": Team limit reached"
	}
	return message
}

func IsNotFound(err error) bool {
	var apiError *APIError
	return errors.As(err, &apiError) && apiError.StatusCode == http.StatusNotFound &&
		(apiError.Operation == http.MethodGet || apiError.Operation == http.MethodDelete || apiError.Operation == "permission lookup")
}

func NewClient(config Config) (*Client, error) {
	token := strings.TrimSpace(config.Token)
	parts := strings.Split(token, ".")
	if len(token) > 65536 || len(parts) != 3 || parts[0] == "" || parts[2] == "" {
		return nil, errors.New("upbound token must be a personal access token containing an identity claim")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("upbound token has an invalid identity claim")
	}
	var claims struct {
		Identity string `json:"jti"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || claims.Identity == "" || strings.IndexFunc(claims.Identity, unicode.IsControl) >= 0 {
		return nil, errors.New("upbound token has an invalid identity claim")
	}
	endpoint := config.Endpoint
	if endpoint == "" {
		endpoint = DefaultEndpoint
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" || parsed.Opaque != "" || (parsed.Path != "" && parsed.Path != "/") {
		return nil, errors.New("upbound endpoint must be an HTTPS origin without credentials, path, query or fragment")
	}
	loopback := strings.EqualFold(parsed.Hostname(), "localhost")
	if ip := net.ParseIP(parsed.Hostname()); ip != nil {
		loopback = ip.IsLoopback()
	}
	if parsed.Scheme != "https" && (parsed.Scheme != "http" || !loopback) {
		return nil, errors.New("upbound endpoint requires HTTPS; HTTP is allowed only for loopback tests")
	}
	httpClient := &http.Client{}
	if config.HTTPClient != nil {
		copyClient := *config.HTTPClient
		httpClient = &copyClient
	}
	if httpClient.Timeout <= 0 || httpClient.Timeout > 90*time.Second {
		httpClient.Timeout = 90 * time.Second
	}
	httpClient.Jar = nil
	httpClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{endpoint: strings.TrimRight(parsed.String(), "/"), token: token, identity: claims.Identity, http: httpClient, loginGate: make(chan struct{}, 1)}, nil
}

func (c *Client) sessionValue() string { c.mu.RLock(); defer c.mu.RUnlock(); return c.session }
func (c *Client) clearSession(stale string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.session == stale {
		c.session = ""
	}
}

func (c *Client) authenticate(ctx context.Context) (string, error) {
	if session := c.sessionValue(); session != "" {
		return session, nil
	}
	select {
	case c.loginGate <- struct{}{}:
		defer func() { <-c.loginGate }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if session := c.sessionValue(); session != "" {
		return session, nil
	}
	// #nosec G117 -- The login API requires the PAT in memory in this request body; it is never logged or persisted.
	body, err := json.Marshal(struct {
		ID       string `json:"id"`
		Password string `json:"password"`
		Remember bool   `json:"remember"`
	}{c.identity, c.token, true})
	if err != nil {
		return "", errors.New("unable to prepare Upbound authentication")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint+"/v1/login", bytes.NewReader(body))
	if err != nil {
		return "", errors.New("unable to prepare Upbound authentication")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "terraform-provider-upbound")
	response, err := c.http.Do(req)
	if err != nil {
		return "", transportError(ctx, err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", &APIError{StatusCode: response.StatusCode, Operation: "authentication"}
	}
	for _, cookie := range response.Cookies() {
		if cookie.Name == "SID" && cookie.Value != "" && len(cookie.Value) <= 65536 && cookie.Valid() == nil {
			c.mu.Lock()
			c.session = cookie.Value
			c.mu.Unlock()
			return cookie.Value, nil
		}
	}
	return "", errors.New("upbound authentication returned no valid session cookie")
}

func transportError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return errors.New("upbound request failed; check connectivity and TLS configuration")
}

func (c *Client) request(ctx context.Context, method, path string, body, result any) error {
	var encoded []byte
	if body != nil {
		var err error
		encoded, err = json.Marshal(body)
		if err != nil {
			return errors.New("unable to encode Upbound request")
		}
	}
	for attempt := 0; attempt < 2; attempt++ {
		session, err := c.authenticate(ctx)
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, method, c.endpoint+path, bytes.NewReader(encoded))
		if err != nil {
			return errors.New("unable to prepare Upbound request")
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "terraform-provider-upbound")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		// #nosec G124 -- This is an outbound Cookie header, not a browser Set-Cookie response.
		req.AddCookie(&http.Cookie{Name: "SID", Value: session})
		response, err := c.http.Do(req)
		if err != nil {
			return transportError(ctx, err)
		}
		if response.StatusCode == http.StatusUnauthorized {
			_ = response.Body.Close()
			c.clearSession(session)
			if attempt == 0 && method != http.MethodPost && !IsCreateIntent(ctx) {
				continue
			}
			return &APIError{StatusCode: response.StatusCode, Operation: method}
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			data, readErr := io.ReadAll(io.LimitReader(response.Body, maximumResponseSize+1))
			_ = response.Body.Close()
			failure := &APIError{StatusCode: response.StatusCode, Operation: method}
			if response.StatusCode == 435 && method == http.MethodPost && path == "/v1/teams" && readErr == nil && len(data) <= maximumResponseSize {
				var body struct {
					Error string `json:"error"`
				}
				if json.Unmarshal(data, &body) == nil {
					message := strings.TrimSuffix(strings.Join(strings.Fields(strings.ToLower(body.Error)), " "), ".")
					failure.teamLimitReached = message == "you have reached your maximum number of teams"
				}
			}
			return failure
		}
		if result == nil {
			_ = response.Body.Close()
			return nil
		}
		data, readErr := io.ReadAll(io.LimitReader(response.Body, maximumResponseSize+1))
		_ = response.Body.Close()
		if readErr != nil || len(data) > maximumResponseSize {
			return &SuccessfulResponseError{StatusCode: response.StatusCode, Operation: method}
		}
		if err := json.Unmarshal(data, result); err != nil {
			return &SuccessfulResponseError{StatusCode: response.StatusCode, Operation: method}
		}
		return nil
	}
	return errors.New("upbound authentication refresh limit reached")
}
