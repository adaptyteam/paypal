package paypal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"strings"
	"sync"
	"time"
)

const (
	// APIBaseSandBox points to the sandbox (testing) version of the PayPal REST API.
	APIBaseSandBox = "https://api-m.sandbox.paypal.com"

	// APIBaseLive points to the live (production) version of the PayPal REST API.
	APIBaseLive = "https://api-m.paypal.com"

	// RequestNewTokenBeforeExpiresIn is the lead time before token expiry at which
	// SendWithAuth proactively refreshes the OAuth2 access token.
	RequestNewTokenBeforeExpiresIn = 60 * time.Second

	// DefaultHTTPTimeout is the default request timeout configured on the
	// underlying *http.Client created by NewClient.
	DefaultHTTPTimeout = 30 * time.Second

	maxErrorBodyBytes = 1 << 20  // 1 MiB cap for reading non-2xx error bodies and SetLog previews
	maxDrainBodyBytes = 64 << 10 // 64 KiB cap when draining unread response bodies for HTTP keep-alive reuse
)

// Operation describes the PayPal API operation being executed. Domain methods
// and OAuth2 token refreshes attach it to the outgoing *http.Request context so
// http.RoundTripper instrumentation (OpenTelemetry, Prometheus, structured
// loggers) can emit low-cardinality route labels instead of raw URLs with IDs.
type Operation struct {
	Name          string // Go client method name, e.g. "CaptureOrder", "GetAccessToken"
	Method        string // HTTP method, e.g. "POST"
	RouteTemplate string // PayPal OpenAPI path template, e.g. "/v2/checkout/orders/{id}/capture"
}

type operationCtxKey struct{}

// OperationFromContext returns the PayPal Operation attached to ctx by the SDK,
// if present.
func OperationFromContext(ctx context.Context) (Operation, bool) {
	if ctx == nil {
		return Operation{}, false
	}
	op, ok := ctx.Value(operationCtxKey{}).(Operation)
	return op, ok
}

func withOperation(ctx context.Context, op Operation) context.Context {
	return context.WithValue(ctx, operationCtxKey{}, op)
}

// ResponseMeta holds HTTP response metadata captured from a completed PayPal
// API call via WithResponseMeta (populated on both 2xx responses and HTTP error
// responses when an upstream response was received).
type ResponseMeta struct {
	StatusCode int
	DebugID    string
	Header     http.Header
}

type callConfig struct {
	reqModifiers []func(*http.Request)
	respMeta     *ResponseMeta
}

func buildCallConfig(opts []CallOption) callConfig {
	var cfg callConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return cfg
}

// CallOption customizes an individual PayPal API call (for example,
// idempotency keys, Prefer headers, or response metadata capture) without
// mutating shared Client state.
type CallOption func(*callConfig)

// WithRequestModifier registers a custom request mutator to run before sending
// the outgoing HTTP request.
func WithRequestModifier(fn func(*http.Request)) CallOption {
	return func(cfg *callConfig) {
		if fn != nil {
			cfg.reqModifiers = append(cfg.reqModifiers, fn)
		}
	}
}

// WithResponseMeta populates meta with HTTP response metadata (including
// PayPal's Paypal-Debug-Id correlation header) from the completed call.
func WithResponseMeta(meta *ResponseMeta) CallOption {
	return func(cfg *callConfig) {
		cfg.respMeta = meta
	}
}

// WithRequestID sets the PayPal-Request-Id idempotency header on the request.
// Empty values are ignored.
func WithRequestID(id string) CallOption {
	return WithRequestModifier(func(req *http.Request) {
		if id != "" {
			req.Header.Set("PayPal-Request-Id", id)
		}
	})
}

// WithPreferRepresentation requests PayPal's full resource representation
// (`Prefer: return=representation`) for this request.
func WithPreferRepresentation() CallOption {
	return WithRequestModifier(func(req *http.Request) {
		req.Header.Set("Prefer", "return=representation")
	})
}

// WithPreferMinimal requests PayPal's minimal resource representation
// (`Prefer: return=minimal`) for this request.
func WithPreferMinimal() CallOption {
	return WithRequestModifier(func(req *http.Request) {
		req.Header.Set("Prefer", "return=minimal")
	})
}

// WithPartnerAttributionID sets the PayPal-Partner-Attribution-Id (BN code) header.
func WithPartnerAttributionID(id string) CallOption {
	return WithRequestModifier(func(req *http.Request) {
		if id != "" {
			req.Header.Set("PayPal-Partner-Attribution-Id", id)
		}
	})
}

// WithAuthAssertion sets the PayPal-Auth-Assertion JWT header for third-party
// API calls on behalf of a merchant.
func WithAuthAssertion(jwt string) CallOption {
	return WithRequestModifier(func(req *http.Request) {
		if jwt != "" {
			req.Header.Set("PayPal-Auth-Assertion", jwt)
		}
	})
}

// WithMockResponse sets the PayPal-Mock-Response sandbox testing header.
// Doc: https://developer.paypal.com/tools/sandbox/negative-testing/request-headers/
func WithMockResponse(mockApplicationCodes string) CallOption {
	return WithRequestModifier(func(req *http.Request) {
		if mockApplicationCodes == "" {
			return
		}
		payload, err := json.Marshal(struct {
			MockApplicationCodes string `json:"mock_application_codes"`
		}{MockApplicationCodes: mockApplicationCodes})
		if err == nil {
			req.Header.Set("PayPal-Mock-Response", string(payload))
		}
	})
}

// WithHeader sets an arbitrary HTTP header on the outgoing request.
func WithHeader(key, value string) CallOption {
	return WithRequestModifier(func(req *http.Request) {
		if key != "" {
			req.Header.Set(key, value)
		}
	})
}

// withDefaultPreferRepresentation prepends WithPreferRepresentation() before
// caller-supplied options so callers can still override with WithPreferMinimal().
func withDefaultPreferRepresentation(opts []CallOption) []CallOption {
	all := make([]CallOption, 0, len(opts)+1)
	all = append(all, WithPreferRepresentation())
	all = append(all, opts...)
	return all
}

type tokenRefresh struct {
	done           chan struct{}
	snap           authSnapshot
	err            error
	leaderCanceled bool
}

// Client represents a PayPal REST API client.
// All methods on Client are safe for concurrent use by multiple goroutines.
type Client struct {
	mu                   sync.Mutex
	logMu                sync.Mutex
	httpClient           *http.Client
	clientID             string
	secret               string
	apiBase              string
	log                  io.Writer
	token                *TokenResponse
	tokenExpiresAt       time.Time
	tokenGen             uint64
	refresh              *tokenRefresh
	returnRepresentation bool
}

// ClientOption configures a Client during NewClient construction.
type ClientOption func(*clientConfig)

type clientConfig struct {
	httpClient           *http.Client
	transport            http.RoundTripper
	hasTransport         bool
	timeout              time.Duration
	hasTimeout           bool
	log                  io.Writer
	accessToken          string
	returnRepresentation bool
}

// WithHTTPClient sets the base *http.Client used by the PayPal Client.
// A shallow copy is made so WithTransport and WithTimeout never mutate the
// caller's *http.Client. Passing nil keeps the default client.
func WithHTTPClient(hc *http.Client) ClientOption {
	return func(cfg *clientConfig) {
		if hc != nil {
			cp := *hc
			cfg.httpClient = &cp
		}
	}
}

// WithTransport sets the http.RoundTripper on the Client's underlying
// *http.Client while preserving DefaultHTTPTimeout (or any timeout set via
// WithTimeout / WithHTTPClient).
func WithTransport(rt http.RoundTripper) ClientOption {
	return func(cfg *clientConfig) {
		cfg.transport = rt
		cfg.hasTransport = true
	}
}

// WithTimeout sets the request timeout on the Client's underlying *http.Client
// without replacing its Transport.
func WithTimeout(d time.Duration) ClientOption {
	return func(cfg *clientConfig) {
		cfg.timeout = d
		cfg.hasTimeout = true
	}
}

// WithLog configures a development/sandbox debug logger on the Client
// (see SetLog for redaction and PII caveats).
func WithLog(w io.Writer) ClientOption {
	return func(cfg *clientConfig) {
		cfg.log = w
	}
}

// WithAccessToken configures a pre-fetched static bearer token on the Client
// (manually configured tokens are not automatically refreshed).
func WithAccessToken(token string) ClientOption {
	return func(cfg *clientConfig) {
		cfg.accessToken = token
	}
}

// WithReturnRepresentation sets whether `Prefer: return=representation` is sent
// by default on all requests made by this Client.
func WithReturnRepresentation(enabled bool) ClientOption {
	return func(cfg *clientConfig) {
		cfg.returnRepresentation = enabled
	}
}

// NewClient creates a new PayPal REST API Client with DefaultHTTPTimeout.
// apiBase is typically paypal.APIBaseSandBox or paypal.APIBaseLive.
func NewClient(clientID, secret, apiBase string, opts ...ClientOption) (*Client, error) {
	apiBase = strings.TrimRight(apiBase, "/")
	if clientID == "" || secret == "" || apiBase == "" {
		return nil, errors.New("ClientID, Secret and APIBase are required to create a Client")
	}

	var cfg clientConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	hc := cfg.httpClient
	if hc == nil {
		hc = &http.Client{Timeout: DefaultHTTPTimeout}
	}
	if cfg.hasTransport {
		hc.Transport = cfg.transport
	}
	if cfg.hasTimeout {
		hc.Timeout = cfg.timeout
	}

	c := &Client{
		httpClient:           hc,
		clientID:             clientID,
		secret:               secret,
		apiBase:              apiBase,
		log:                  cfg.log,
		returnRepresentation: cfg.returnRepresentation,
	}
	if cfg.accessToken != "" {
		c.token = &TokenResponse{Token: cfg.accessToken}
	}
	return c, nil
}

// APIBase returns the normalized base URL configured on the Client.
func (c *Client) APIBase() string {
	return c.apiBase
}

// Token returns a copy of the currently cached OAuth2 token, or nil if no token
// has been fetched or configured yet.
func (c *Client) Token() *TokenResponse {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token == nil {
		return nil
	}
	cp := *c.token
	return &cp
}

// GetAccessToken fetches a fresh OAuth2 access token using client credentials
// and caches it on the Client.
// Endpoint: POST /v1/oauth2/token
func (c *Client) GetAccessToken(ctx context.Context) (*TokenResponse, error) {
	c.mu.Lock()
	httpClient := c.httpClient
	c.mu.Unlock()

	tok, err := c.fetchAccessToken(ctx, httpClient)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	c.token = tok
	c.tokenExpiresAt = time.Now().Add(tok.ExpiresIn.ToDuration())
	c.tokenGen++
	c.mu.Unlock()

	cp := *tok
	return &cp, nil
}

func (c *Client) fetchAccessToken(ctx context.Context, httpClient *http.Client) (*TokenResponse, error) {
	opCtx := withOperation(ctx, Operation{
		Name:          "GetAccessToken",
		Method:        http.MethodPost,
		RouteTemplate: "/v1/oauth2/token",
	})
	buf := bytes.NewBufferString("grant_type=client_credentials")
	req, err := http.NewRequestWithContext(opCtx, http.MethodPost, c.apiBase+"/v1/oauth2/token", buf)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(c.clientID, c.secret)

	response := &TokenResponse{}
	if _, err := c.send(req, response, httpClient, false, true, callConfig{}); err != nil {
		return nil, err
	}
	if response.Token == "" {
		return nil, errors.New("paypal: oauth2 token response missing access_token")
	}

	return response, nil
}

type authSnapshot struct {
	token      string
	tokenGen   uint64
	managed    bool
	httpClient *http.Client
	returnRep  bool
}

// getValidToken returns a valid cached bearer token or performs a singleflight
// refresh without holding c.mu across network I/O, so waiting callers strictly
// respect their own ctx cancellation and deadlines and share both successes and
// non-context failures without a serial thundering herd.
func (c *Client) getValidToken(ctx context.Context) (authSnapshot, error) {
	for {
		c.mu.Lock()
		if c.token != nil && (c.tokenExpiresAt.IsZero() || time.Until(c.tokenExpiresAt) >= RequestNewTokenBeforeExpiresIn) {
			snap := authSnapshot{
				token:      c.token.Token,
				tokenGen:   c.tokenGen,
				managed:    !c.tokenExpiresAt.IsZero(),
				httpClient: c.httpClient,
				returnRep:  c.returnRepresentation,
			}
			c.mu.Unlock()
			return snap, nil
		}
		if flight := c.refresh; flight != nil {
			c.mu.Unlock()
			select {
			case <-ctx.Done():
				return authSnapshot{}, ctx.Err()
			case <-flight.done:
				if flight.leaderCanceled {
					continue
				}
				if flight.err != nil {
					return authSnapshot{}, flight.err
				}
				// Re-read Client state in case SetAccessToken/SetHTTPClient ran
				// concurrently; otherwise reuse the coalesced snapshot directly
				// (preventing serial re-fetches even for short-TTL tokens).
				c.mu.Lock()
				snap := flight.snap
				if c.token != nil && c.tokenGen != flight.snap.tokenGen {
					snap.token = c.token.Token
					snap.tokenGen = c.tokenGen
					snap.managed = !c.tokenExpiresAt.IsZero()
				}
				snap.httpClient = c.httpClient
				snap.returnRep = c.returnRepresentation
				c.mu.Unlock()
				return snap, nil
			}
		}

		flight := &tokenRefresh{done: make(chan struct{})}
		c.refresh = flight
		startGen := c.tokenGen
		httpClient := c.httpClient
		c.mu.Unlock()

		var snap authSnapshot
		err := func() (err error) {
			completed := false
			defer func() {
				c.mu.Lock()
				if !completed {
					flight.leaderCanceled = true
				}
				c.refresh = nil
				close(flight.done)
				c.mu.Unlock()
			}()

			tok, fetchErr := c.fetchAccessToken(ctx, httpClient)
			c.mu.Lock()
			if fetchErr != nil {
				flight.err = fetchErr
				flight.leaderCanceled = ctx.Err() != nil
				completed = true
				c.mu.Unlock()
				return fetchErr
			}

			if c.tokenGen == startGen {
				c.token = tok
				c.tokenExpiresAt = time.Now().Add(tok.ExpiresIn.ToDuration())
				c.tokenGen++
			}
			tokenStr := tok.Token
			if c.token != nil {
				tokenStr = c.token.Token
			}
			snap = authSnapshot{
				token:      tokenStr,
				tokenGen:   c.tokenGen,
				managed:    !c.tokenExpiresAt.IsZero(),
				httpClient: c.httpClient,
				returnRep:  c.returnRepresentation,
			}
			flight.snap = snap
			completed = true
			c.mu.Unlock()
			return nil
		}()
		if err != nil {
			return authSnapshot{}, err
		}
		return snap, nil
	}
}

// invalidateToken clears an auto-managed cached token only if its generation
// still matches gen, avoiding clobbering a token refreshed concurrently.
func (c *Client) invalidateToken(gen uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.tokenGen == gen && !c.tokenExpiresAt.IsZero() {
		c.token = nil
		c.tokenExpiresAt = time.Time{}
		c.tokenGen++
	}
}

// SetHTTPClient sets the underlying *http.Client used for requests.
// Passing nil resets the client to a new *http.Client with DefaultHTTPTimeout.
func (c *Client) SetHTTPClient(client *http.Client) {
	if client == nil {
		client = &http.Client{Timeout: DefaultHTTPTimeout}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.httpClient = client
}

// SetAccessToken sets a pre-fetched bearer token on the client.
// Tokens configured manually are not automatically refreshed.
// Passing an empty string clears the cached token so the next authenticated
// request fetches a new OAuth2 token.
func (c *Client) SetAccessToken(token string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tokenGen++
	c.tokenExpiresAt = time.Time{}
	if token == "" {
		c.token = nil
		return
	}
	c.token = &TokenResponse{Token: token}
}

// SetLog configures an io.Writer to dump outgoing HTTP requests and responses
// for local or sandbox debugging. Writes are synchronized internally,
// Authorization and PayPal-Auth-Assertion headers are redacted, response body
// previews are capped at 1 MiB, and OAuth token exchange bodies are omitted.
//
// Intended for development/sandbox debugging only: API request and response
// bodies may contain buyer PII or payment instrument data. For production
// observability, wrap SetHTTPClient with an http.RoundTripper reading
// OperationFromContext(req.Context()) and/or capture Paypal-Debug-Id via
// WithResponseMeta.
func (c *Client) SetLog(log io.Writer) {
	c.logMu.Lock()
	defer c.logMu.Unlock()
	c.log = log
}

// SetReturnRepresentation controls whether `Prefer: return=representation` is
// sent by default on all requests made by this Client. Prefer
// WithPreferRepresentation() on individual calls when only specific requests
// need full responses.
func (c *Client) SetReturnRepresentation(enabled bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.returnRepresentation = enabled
}

func (c *Client) hasLogger() bool {
	c.logMu.Lock()
	ok := c.log != nil
	c.logMu.Unlock()
	return ok
}

func (c *Client) writeLog(format string, args ...any) {
	c.logMu.Lock()
	if c.log != nil {
		_, _ = fmt.Fprintf(c.log, format, args...)
	}
	c.logMu.Unlock()
}

// redactHTTPDump masks Authorization and PayPal-Auth-Assertion header values in
// httputil dump output without modifying the HTTP body.
func redactHTTPDump(dump []byte) []byte {
	sep := []byte("\r\n\r\n")
	head, body, hasSep := bytes.Cut(dump, sep)
	lines := bytes.Split(head, []byte("\r\n"))
	changed := false
	for i, line := range lines {
		colon := bytes.IndexByte(line, ':')
		if colon <= 0 {
			continue
		}
		name := string(line[:colon])
		if strings.EqualFold(name, "Authorization") || strings.EqualFold(name, "PayPal-Auth-Assertion") {
			lines[i] = append(append([]byte(nil), line[:colon]...), ": [REDACTED]"...)
			changed = true
		}
	}
	if !changed {
		return dump
	}
	out := bytes.Join(lines, []byte("\r\n"))
	if hasSep {
		out = append(out, sep...)
		out = append(out, body...)
	}
	return out
}

// Send executes an HTTP request and unmarshals a JSON response body into v
// (or copies raw bytes if v implements io.Writer).
func (c *Client) Send(req *http.Request, v any, opts ...CallOption) error {
	c.mu.Lock()
	httpClient := c.httpClient
	returnRep := c.returnRepresentation
	c.mu.Unlock()
	_, err := c.send(req, v, httpClient, returnRep, false, buildCallConfig(opts))
	return err
}

func (c *Client) send(req *http.Request, v any, httpClient *http.Client, returnRep, isAuthReq bool, cfg callConfig) (bool, error) {
	if req == nil {
		return false, errors.New("paypal: nil HTTP request")
	}
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "application/json")
	}
	if req.Header.Get("Accept-Language") == "" {
		req.Header.Set("Accept-Language", "en_US")
	}
	// PayPal's API gateway requires Content-Type: application/json even on
	// bodyless POST action endpoints (otherwise returning 415).
	if req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if returnRep && req.Header.Get("Prefer") == "" {
		req.Header.Set("Prefer", "return=representation")
	}
	for _, mod := range cfg.reqModifiers {
		mod(req)
	}

	if httpClient == nil {
		httpClient = http.DefaultClient
	}

	if c.hasLogger() {
		if reqDump, err := httputil.DumpRequestOut(req, !isAuthReq); err == nil {
			c.writeLog("Request: %s\n", redactHTTPDump(reqDump))
		}
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return false, err
	}
	if resp.Body == nil {
		resp.Body = http.NoBody
	}
	origBody := resp.Body
	defer func() {
		// Drain bounded trailing bytes so net/http can reuse HTTP/1.1 keep-alive
		// connections even when v == nil or JSON decoding leaves whitespace.
		_, _ = io.Copy(io.Discard, io.LimitReader(origBody, maxDrainBodyBytes))
		_ = origBody.Close()
	}()

	if cfg.respMeta != nil {
		cfg.respMeta.StatusCode = resp.StatusCode
		cfg.respMeta.DebugID = resp.Header.Get("Paypal-Debug-Id")
		cfg.respMeta.Header = resp.Header.Clone()
	}

	if c.hasLogger() {
		if respDump, err := httputil.DumpResponse(resp, false); err == nil {
			if isAuthReq {
				c.writeLog("Response from %s: %s\n", req.URL, redactHTTPDump(respDump))
			} else {
				// Bound response body preview to maxErrorBodyBytes so SetLog
				// never triggers unbounded allocations on large error/stream bodies.
				preview, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes+1))
				resp.Body = io.NopCloser(io.MultiReader(bytes.NewReader(preview), origBody))
				loggedBody := preview
				suffix := ""
				if len(preview) > maxErrorBodyBytes {
					loggedBody = preview[:maxErrorBodyBytes]
					suffix = "\n... [truncated]"
				}
				c.writeLog("Response from %s: %s%s%s\n", req.URL, redactHTTPDump(respDump), loggedBody, suffix)
			}
		}
	}

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
		resp.Body = io.NopCloser(bytes.NewReader(data))

		errResp := &ErrorResponse{
			Response:   resp,
			StatusCode: resp.StatusCode,
			RawBody:    data,
		}
		if readErr == nil && len(data) > 0 {
			// Best-effort JSON decode: preserve StatusCode and RawBody if the
			// upstream gateway returned HTML or non-JSON text.
			_ = json.Unmarshal(data, errResp)
			if errResp.Name == "" || errResp.Message == "" {
				// PayPal's OAuth2 /v1/oauth2/token returns RFC 6749 error fields.
				var oauthErr struct {
					Error            string `json:"error"`
					ErrorDescription string `json:"error_description"`
				}
				if json.Unmarshal(data, &oauthErr) == nil {
					if errResp.Name == "" {
						errResp.Name = oauthErr.Error
					}
					if errResp.Message == "" {
						errResp.Message = oauthErr.ErrorDescription
					}
				}
			}
		}
		if errResp.DebugID == "" {
			errResp.DebugID = resp.Header.Get("Paypal-Debug-Id")
		}
		if cfg.respMeta != nil && cfg.respMeta.DebugID == "" {
			cfg.respMeta.DebugID = errResp.DebugID
		}
		return false, errResp
	}

	// Do not gate on resp.ContentLength == 0: custom RoundTrippers (such as test
	// stubs constructing &http.Response{StatusCode: 200, Body: ...}) commonly
	// leave ContentLength zero-initialized while providing a non-empty Body.
	// Truly empty 2xx bodies are handled by io.EOF below (and n > 0 for io.Writer).
	if v == nil || resp.StatusCode == http.StatusNoContent {
		return false, nil
	}

	if w, ok := v.(io.Writer); ok {
		n, err := io.Copy(w, resp.Body)
		return n > 0, err
	}

	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// SendWithAuth applies an OAuth2 Bearer token (fetching or refreshing it as
// needed) and executes the request.
func (c *Client) SendWithAuth(req *http.Request, v any, opts ...CallOption) error {
	_, err := c.sendWithAuth(req, v, opts...)
	return err
}

func (c *Client) sendWithAuth(req *http.Request, v any, opts ...CallOption) (bool, error) {
	if req == nil {
		return false, errors.New("paypal: nil HTTP request")
	}
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	cfg := buildCallConfig(opts)
	snap, err := c.getValidToken(req.Context())
	if err != nil {
		return false, err
	}
	req.Header.Set("Authorization", "Bearer "+snap.token)
	decoded, err := c.send(req, v, snap.httpClient, snap.returnRep, false, cfg)
	if err == nil || !snap.managed {
		return decoded, err
	}

	var errResp *ErrorResponse
	if !errors.As(err, &errResp) || errResp.StatusCode != http.StatusUnauthorized {
		return decoded, err
	}

	// Auto-managed OAuth2 token was rejected before local expiry (e.g. revoked,
	// scope change, or clock skew): invalidate it so subsequent calls recover
	// immediately, and retry once if the request body is empty or replayable.
	// Note: httputil.DumpRequestOut converts a nil Body into http.NoBody.
	c.invalidateToken(snap.tokenGen)
	hasBody := req.Body != nil && req.Body != http.NoBody
	if hasBody && req.GetBody == nil {
		return false, err
	}

	snap, err = c.getValidToken(req.Context())
	if err != nil {
		return false, err
	}
	if hasBody {
		body, bodyErr := req.GetBody()
		if bodyErr != nil {
			return false, err
		}
		req.Body = body
	}
	req.Header.Set("Authorization", "Bearer "+snap.token)
	// Preserve respMeta on retry so it reflects the final response, while
	// skipping reqModifiers that were already applied on attempt 1.
	retryCfg := callConfig{respMeta: cfg.respMeta}
	return c.send(req, v, snap.httpClient, snap.returnRep, false, retryCfg)
}

// SendWithBasicAuth applies HTTP Basic Auth (ClientID:Secret) and executes the request.
func (c *Client) SendWithBasicAuth(req *http.Request, v any, opts ...CallOption) error {
	if req == nil {
		return errors.New("paypal: nil HTTP request")
	}
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	req.SetBasicAuth(c.clientID, c.secret)
	return c.Send(req, v, opts...)
}

// NewRequest constructs an HTTP request, JSON-encoding payload when non-nil
// (including guarding against typed nil pointers, maps, and slices).
func (c *Client) NewRequest(ctx context.Context, method, reqURL string, payload any) (*http.Request, error) {
	var buf io.Reader
	if !isNilPayload(payload) {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		buf = bytes.NewReader(b)
	}
	return http.NewRequestWithContext(ctx, method, reqURL, buf)
}

// do is the shared internal helper used by domain methods to validate/escape
// route parameters, attach low-cardinality Operation metadata to ctx, encode
// query parameters, authenticate, send, and decode a PayPal API request.
func (c *Client) do(ctx context.Context, opName, method, routeTemplate string, pathArgs []string, queryParams, payload, out any, opts ...CallOption) error {
	_, err := c.doOptional(ctx, opName, method, routeTemplate, pathArgs, queryParams, payload, out, opts...)
	return err
}

// doOptional behaves like do and additionally reports whether a response body
// was decoded into out (false on 204 No Content or empty 202 Accepted).
func (c *Client) doOptional(ctx context.Context, opName, method, routeTemplate string, pathArgs []string, queryParams, payload, out any, opts ...CallOption) (bool, error) {
	path, err := expandRouteTemplate(routeTemplate, pathArgs)
	if err != nil {
		return false, err
	}

	fullURL := c.apiBase + path
	if q := encodeQueryParams(queryParams); len(q) > 0 {
		fullURL += "?" + q.Encode()
	}

	opCtx := withOperation(ctx, Operation{
		Name:          opName,
		Method:        method,
		RouteTemplate: routeTemplate,
	})
	req, err := c.NewRequest(opCtx, method, fullURL, payload)
	if err != nil {
		return false, err
	}
	return c.sendWithAuth(req, out, opts...)
}
