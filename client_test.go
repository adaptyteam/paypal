package paypal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/adaptyteam/paypal/v5/orders"
	"github.com/adaptyteam/paypal/v5/payments"
	"github.com/adaptyteam/paypal/v5/subscriptions"
)

// roundTripFunc adapts a function into an http.RoundTripper.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

// handlerClient builds a *Client whose HTTP transport dispatches directly to h
// in-memory via httptest.NewRecorder (no TCP sockets, safe in sandboxed CI).
func handlerClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	c, err := NewClient("cid", "csec", "https://paypal.test")
	if err != nil {
		t.Fatal(err)
	}
	c.SetHTTPClient(&http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			h(rec, r)
			resp := rec.Result()
			resp.Request = r
			return resp, nil
		}),
	})
	return c
}

func TestNewClient(t *testing.T) {
	if c, err := NewClient("", "", ""); err == nil || c != nil {
		t.Fatalf("expected error and nil client, got c=%v err=%v", c, err)
	}
	if c, err := NewClient("id", "secret", "///"); err == nil || c != nil {
		t.Fatalf("expected error for slash-only apiBase, got c=%v err=%v", c, err)
	}
	c, err := NewClient("id", "secret", APIBaseSandBox+"/")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.APIBase() != APIBaseSandBox {
		t.Fatalf("expected trimmed APIBase %q, got %q", APIBaseSandBox, c.APIBase())
	}
	if c.httpClient == nil || c.httpClient.Timeout != DefaultHTTPTimeout {
		t.Fatalf("expected default HTTP timeout %v, got %+v", DefaultHTTPTimeout, c.httpClient)
	}
	if c.Token() != nil {
		t.Fatalf("expected nil initial token, got %+v", c.Token())
	}

	// Token() returns a copy, and SetAccessToken("") clears it.
	c.SetAccessToken("manual-tok")
	tok := c.Token()
	if tok == nil || tok.Token != "manual-tok" {
		t.Fatalf("unexpected token: %+v", tok)
	}
	tok.Token = "mutated"
	if c.Token().Token != "manual-tok" {
		t.Fatal("Token() did not return an isolated copy")
	}
	c.SetAccessToken("")
	if c.Token() != nil {
		t.Fatalf("expected SetAccessToken(\"\") to clear token, got %+v", c.Token())
	}

	// SetHTTPClient(nil) restores DefaultHTTPTimeout instead of nil.
	c.SetHTTPClient(nil)
	if c.httpClient == nil || c.httpClient.Timeout != DefaultHTTPTimeout {
		t.Fatalf("expected DefaultHTTPTimeout after SetHTTPClient(nil), got %+v", c.httpClient)
	}
}

func TestNewClientOptions(t *testing.T) {
	// WithTransport preserves DefaultHTTPTimeout.
	var rtCalled bool
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rtCalled = true
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"id":"ORD-1"}`)),
			Request:    r,
		}, nil
	})
	var logBuf bytes.Buffer
	c, err := NewClient("id", "sec", APIBaseSandBox,
		WithTransport(rt),
		WithAccessToken("static-tok"),
		WithReturnRepresentation(true),
		WithLog(&logBuf),
	)
	if err != nil {
		t.Fatal(err)
	}
	if c.httpClient.Timeout != DefaultHTTPTimeout {
		t.Fatalf("WithTransport should preserve DefaultHTTPTimeout (%v), got %v", DefaultHTTPTimeout, c.httpClient.Timeout)
	}
	if _, err := c.GetOrder(context.Background(), "ORD-1", nil); err != nil {
		t.Fatal(err)
	}
	if !rtCalled || logBuf.Len() == 0 {
		t.Fatalf("expected custom transport called=%v and log written=%d", rtCalled, logBuf.Len())
	}

	// WithHTTPClient + WithTimeout does not mutate the caller's *http.Client,
	// regardless of option order.
	base := &http.Client{Timeout: 5 * time.Second, Transport: rt}
	c2, err := NewClient("id", "sec", APIBaseSandBox,
		WithTimeout(15*time.Second),
		WithHTTPClient(base),
	)
	if err != nil {
		t.Fatal(err)
	}
	if c2.httpClient.Timeout != 15*time.Second || c2.httpClient.Transport == nil {
		t.Fatalf("unexpected c2 httpClient: %+v", c2.httpClient)
	}
	if base.Timeout != 5*time.Second {
		t.Fatalf("caller's *http.Client was mutated: timeout=%v", base.Timeout)
	}
}

func TestClientConcurrentAuthAndRefresh(t *testing.T) {
	var tokenHits atomic.Int32
	var apiHits atomic.Int32

	c := handlerClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/oauth2/token":
			n := tokenHits.Add(1)
			user, pass, ok := r.BasicAuth()
			if !ok || user != "cid" || pass != "csec" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"tok-` + string(rune('0'+n)) + `","token_type":"Bearer","expires_in":3600}`))
		case "/v2/checkout/orders/ORD-1":
			apiHits.Add(1)
			if got := r.Header.Get("Authorization"); !strings.HasPrefix(got, "Bearer tok-") {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"ORD-1","status":"CREATED"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	// Launch concurrent requests against an unauthenticated client: only one
	// OAuth token request should be issued and all calls should succeed cleanly
	// under -race.
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		wg.Go(func() {
			o, err := c.GetOrder(context.Background(), "ORD-1", nil)
			if err != nil {
				errs <- err
				return
			}
			if o.ID == nil || *o.ID != "ORD-1" {
				errs <- errors.New("unexpected order ID")
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent GetOrder failed: %v", err)
	}

	if got := tokenHits.Load(); got != 1 {
		t.Fatalf("expected exactly 1 OAuth token request, got %d", got)
	}
	if got := apiHits.Load(); got != workers {
		t.Fatalf("expected %d API hits, got %d", workers, got)
	}

	// Force token near expiry and verify proactive refresh.
	c.mu.Lock()
	c.tokenExpiresAt = time.Now().Add(10 * time.Second)
	c.mu.Unlock()

	if _, err := c.GetOrder(context.Background(), "ORD-1", nil); err != nil {
		t.Fatalf("post-expiry refresh failed: %v", err)
	}
	if got := tokenHits.Load(); got != 2 {
		t.Fatalf("expected token refresh (2 hits), got %d", got)
	}
}

func TestClientRefreshRespectsWaiterContextAndEmptyTokenError(t *testing.T) {
	t.Run("waiter cancels without blocking on slow leader refresh", func(t *testing.T) {
		refreshStarted := make(chan struct{})
		releaseRefresh := make(chan struct{})

		c := handlerClient(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/oauth2/token":
				close(refreshStarted)
				<-releaseRefresh
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"access_token":"tok-slow","token_type":"Bearer","expires_in":3600}`))
			case "/v2/checkout/orders/ORD-1":
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"ORD-1"}`))
			}
		})

		leaderDone := make(chan error, 1)
		go func() {
			_, err := c.GetOrder(context.Background(), "ORD-1", nil)
			leaderDone <- err
		}()

		<-refreshStarted

		shortCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		start := time.Now()
		_, err := c.GetOrder(shortCtx, "ORD-1", nil)
		elapsed := time.Since(start)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded for waiter, got %v", err)
		}
		if elapsed > 500*time.Millisecond {
			t.Fatalf("waiter blocked too long (%v)", elapsed)
		}

		close(releaseRefresh)
		if err := <-leaderDone; err != nil {
			t.Fatalf("leader failed: %v", err)
		}
	})

	t.Run("empty access_token returns error instead of panicking", func(t *testing.T) {
		c := handlerClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token_type":"Bearer","expires_in":3600}`))
		})
		if _, err := c.GetOrder(context.Background(), "ORD-1", nil); err == nil {
			t.Fatal("expected error when OAuth response omits access_token")
		}
	})

	t.Run("singleflight coalesces concurrent OAuth errors and short-TTL tokens", func(t *testing.T) {
		var errorHits atomic.Int32
		gate := make(chan struct{})
		cErr := handlerClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/oauth2/token" {
				if errorHits.Add(1) == 1 {
					<-gate
				}
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"invalid_client","error_description":"Client Authentication failed"}`))
			}
		})

		const workers = 12
		var wg sync.WaitGroup
		errs := make(chan error, workers)
		for range workers {
			wg.Go(func() {
				_, err := cErr.GetOrder(context.Background(), "ORD-1", nil)
				errs <- err
			})
		}
		time.Sleep(20 * time.Millisecond)
		close(gate)
		wg.Wait()
		close(errs)

		if got := errorHits.Load(); got != 1 {
			t.Fatalf("expected coalesced OAuth error (1 hit), got %d hits", got)
		}
		for err := range errs {
			var errResp *ErrorResponse
			if !errors.As(err, &errResp) || errResp.Name != "invalid_client" || errResp.Message != "Client Authentication failed" {
				t.Fatalf("expected RFC 6749 OAuth error decoded into Name/Message, got %v", err)
			}
		}

		// Short-TTL token (< 60s) should also be shared among co-flight callers without serial re-fetches.
		var shortHits atomic.Int32
		gate2 := make(chan struct{})
		cShort := handlerClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/oauth2/token" {
				if shortHits.Add(1) == 1 {
					<-gate2
				}
				_, _ = w.Write([]byte(`{"access_token":"short-tok","token_type":"Bearer","expires_in":10}`))
				return
			}
			_, _ = w.Write([]byte(`{"id":"ORD-1"}`))
		})
		var wg2 sync.WaitGroup
		for range workers {
			wg2.Go(func() {
				if _, err := cShort.GetOrder(context.Background(), "ORD-1", nil); err != nil {
					t.Errorf("short-TTL GetOrder failed: %v", err)
				}
			})
		}
		time.Sleep(20 * time.Millisecond)
		close(gate2)
		wg2.Wait()
		if got := shortHits.Load(); got != 1 {
			t.Fatalf("expected coalesced short-TTL refresh (1 hit), got %d hits", got)
		}
	})
}

func TestClient401InvalidatesManagedTokenAndRetriesOnce(t *testing.T) {
	t.Run("managed token invalidated and POST body replayed once", func(t *testing.T) {
		var tokenHits, apiHits atomic.Int32
		var seenBodies []string

		c := handlerClient(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/oauth2/token":
				n := tokenHits.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"access_token":"tok-` + string(rune('0'+n)) + `","token_type":"Bearer","expires_in":32400}`))
			case "/v2/checkout/orders":
				apiHits.Add(1)
				body, _ := io.ReadAll(r.Body)
				seenBodies = append(seenBodies, string(body))
				if r.Header.Get("Authorization") == "Bearer tok-1" {
					w.Header().Set("Paypal-Debug-Id", "dbg-401")
					w.WriteHeader(http.StatusUnauthorized)
					_, _ = w.Write([]byte(`{"error":"invalid_token"}`))
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"ORD-RETRIED","status":"CREATED"}`))
			}
		})

		o, err := c.CreateOrder(context.Background(), orders.OrderRequest{
			Intent: orders.CheckoutPaymentIntentCAPTURE,
			PurchaseUnits: []orders.PurchaseUnitRequest{
				{Amount: orders.AmountWithBreakdown{CurrencyCode: "USD", Value: "12.34"}},
			},
		}, WithRequestID("retry-idem-1"))
		if err != nil {
			t.Fatalf("expected transparent 401 retry to succeed, got %v", err)
		}
		if o.ID == nil || *o.ID != "ORD-RETRIED" {
			t.Fatalf("unexpected order: %+v", o)
		}
		if tokenHits.Load() != 2 || apiHits.Load() != 2 {
			t.Fatalf("expected 2 token hits and 2 API hits, got token=%d api=%d", tokenHits.Load(), apiHits.Load())
		}
		if len(seenBodies) != 2 || seenBodies[0] != seenBodies[1] || !strings.Contains(seenBodies[1], `"12.34"`) {
			t.Fatalf("POST body was not replayed intact: %+v", seenBodies)
		}
	})

	t.Run("persistent 401 retries at most once", func(t *testing.T) {
		var tokenHits, apiHits atomic.Int32
		c := handlerClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/oauth2/token" {
				n := tokenHits.Add(1)
				_, _ = w.Write([]byte(`{"access_token":"tok-` + string(rune('0'+n)) + `","token_type":"Bearer","expires_in":32400}`))
				return
			}
			apiHits.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
		})

		_, err := c.GetOrder(context.Background(), "ORD-1", nil)
		var errResp *ErrorResponse
		if !errors.As(err, &errResp) || errResp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expected 401 *ErrorResponse, got %v", err)
		}
		if tokenHits.Load() != 2 || apiHits.Load() != 2 {
			t.Fatalf("expected exactly 1 retry (2 token hits, 2 API hits), got token=%d api=%d", tokenHits.Load(), apiHits.Load())
		}
	})

	t.Run("manual SetAccessToken does not refresh or retry on 401", func(t *testing.T) {
		var tokenHits, apiHits atomic.Int32
		c := handlerClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/oauth2/token" {
				tokenHits.Add(1)
				return
			}
			apiHits.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
		})
		c.SetAccessToken("manual-static-tok")

		_, err := c.GetOrder(context.Background(), "ORD-1", nil)
		if err == nil {
			t.Fatal("expected 401 error")
		}
		if tokenHits.Load() != 0 || apiHits.Load() != 1 {
			t.Fatalf("manual token should not auto-refresh: token=%d api=%d", tokenHits.Load(), apiHits.Load())
		}
	})

	t.Run("401 retry applies CallOption once, updates ResponseMeta, and respects non-replayable bodies", func(t *testing.T) {
		var tokenHits, apiHits atomic.Int32
		var headerValues []string
		var logBuf bytes.Buffer

		c := handlerClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/oauth2/token" {
				n := tokenHits.Add(1)
				_, _ = w.Write([]byte(`{"access_token":"tok-` + string(rune('0'+n)) + `","token_type":"Bearer","expires_in":32400}`))
				return
			}
			apiHits.Add(1)
			headerValues = r.Header.Values("X-Add-Once")
			if r.Header.Get("Authorization") == "Bearer tok-1" {
				w.Header().Set("Paypal-Debug-Id", "dbg-401-stale")
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Paypal-Debug-Id", "dbg-200-retried")
			_, _ = w.Write([]byte(`{"id":"ORD-1"}`))
		})
		c.SetLog(&logBuf)

		addOnce := WithRequestModifier(func(req *http.Request) { req.Header.Add("X-Add-Once", "v") })
		var meta ResponseMeta
		if _, err := c.GetOrder(context.Background(), "ORD-1", nil, addOnce, WithResponseMeta(&meta)); err != nil {
			t.Fatalf("retry with addOnce + SetLog failed: %v", err)
		}
		if len(headerValues) != 1 {
			t.Fatalf("expected CallOption applied once across 401 retry, got values=%v", headerValues)
		}
		if meta.StatusCode != http.StatusOK || meta.DebugID != "dbg-200-retried" {
			t.Fatalf("expected ResponseMeta updated with retried 200 response, got %+v", meta)
		}

		// Non-replayable body (GetBody == nil) invalidates stale token without retrying.
		c2 := handlerClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/oauth2/token" {
				_, _ = w.Write([]byte(`{"access_token":"tok-stale","token_type":"Bearer","expires_in":32400}`))
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
		})
		streamReq, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, c2.APIBase()+"/stream", io.NopCloser(strings.NewReader(`{}`)))
		streamReq.GetBody = nil
		if err := c2.SendWithAuth(streamReq, nil); err == nil {
			t.Fatal("expected 401 for non-replayable body")
		}
		if c2.Token() != nil {
			t.Fatalf("expected stale token invalidated even when body is non-replayable, got %+v", c2.Token())
		}
	})
}

type trackingBody struct {
	r       io.Reader
	drained bool
	closed  bool
}

func (b *trackingBody) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	if errors.Is(err, io.EOF) {
		b.drained = true
	}
	return n, err
}

func (b *trackingBody) Close() error {
	b.closed = true
	return nil
}

func TestClientKeepAliveBodyDrainingAndErrorCap(t *testing.T) {
	t.Run("v==nil drains unread body for keep-alive reuse", func(t *testing.T) {
		body := &trackingBody{r: strings.NewReader(`{"ignored":true}`)}
		c, err := NewClient("cid", "csec", "https://paypal.test")
		if err != nil {
			t.Fatal(err)
		}
		c.SetAccessToken("tok")
		c.SetHTTPClient(&http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode:    http.StatusOK,
					ContentLength: 16,
					Header:        make(http.Header),
					Body:          body,
					Request:       r,
				}, nil
			}),
		})

		if err := c.DeleteWebhook(context.Background(), "WH-1"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !body.drained || !body.closed {
			t.Fatalf("expected body drained=%v closed=%v, want both true", body.drained, body.closed)
		}
	})

	t.Run("JSON decode drains trailing whitespace", func(t *testing.T) {
		body := &trackingBody{r: strings.NewReader("{\"id\":\"ORD-1\"}   \n\n")}
		c, err := NewClient("cid", "csec", "https://paypal.test")
		if err != nil {
			t.Fatal(err)
		}
		c.SetAccessToken("tok")
		c.SetHTTPClient(&http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode:    http.StatusOK,
					ContentLength: -1,
					Header:        make(http.Header),
					Body:          body,
					Request:       r,
				}, nil
			}),
		})

		o, err := c.GetOrder(context.Background(), "ORD-1", nil)
		if err != nil || o.ID == nil || *o.ID != "ORD-1" {
			t.Fatalf("err=%v order=%+v", err, o)
		}
		if !body.drained || !body.closed {
			t.Fatalf("expected trailing bytes drained=%v closed=%v, want both true", body.drained, body.closed)
		}
	})

	t.Run("oversized non-2xx body is capped even with SetLog enabled", func(t *testing.T) {
		big := bytes.Repeat([]byte("X"), maxErrorBodyBytes+4096)
		body := &trackingBody{r: bytes.NewReader(big)}
		c, err := NewClient("cid", "csec", "https://paypal.test")
		if err != nil {
			t.Fatal(err)
		}
		var logBuf bytes.Buffer
		c.SetLog(&logBuf)
		c.SetAccessToken("tok")
		c.SetHTTPClient(&http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode:    http.StatusBadGateway,
					ContentLength: int64(len(big)),
					Header:        make(http.Header),
					Body:          body,
					Request:       r,
				}, nil
			}),
		})

		_, err = c.GetOrder(context.Background(), "ORD-1", nil)
		var errResp *ErrorResponse
		if !errors.As(err, &errResp) {
			t.Fatalf("expected *ErrorResponse, got %T: %v", err, err)
		}
		if len(errResp.RawBody) != maxErrorBodyBytes {
			t.Fatalf("expected RawBody capped at %d bytes, got %d", maxErrorBodyBytes, len(errResp.RawBody))
		}
		if !strings.Contains(logBuf.String(), "[truncated]") {
			t.Fatal("expected truncated marker in bounded SetLog output")
		}
		if !body.closed {
			t.Fatal("expected response body to be closed")
		}
	})
}

func TestClientConcurrentLoggingAndRedaction(t *testing.T) {
	c := handlerClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/oauth2/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"secret-bearer-token-xyz","token_type":"Bearer","expires_in":3600}`))
		case "/v2/checkout/orders/ORD-1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"ORD-1","status":"CREATED"}`))
		}
	})

	// Deliberately use a non-thread-safe *bytes.Buffer to verify SetLog
	// synchronizes concurrent writes cleanly under -race.
	var logBuf bytes.Buffer
	c.SetLog(&logBuf)

	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		wg.Go(func() {
			_, err := c.GetOrder(context.Background(), "ORD-1", nil, WithAuthAssertion("super-secret-assertion-jwt"))
			if err != nil {
				errs <- err
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent logged call failed: %v", err)
	}

	logged := logBuf.String()
	if logged == "" {
		t.Fatal("expected non-empty log output")
	}
	for _, secret := range []string{"secret-bearer-token-xyz", "super-secret-assertion-jwt", "Basic "} {
		if strings.Contains(logged, secret) {
			t.Fatalf("sensitive material %q leaked into log output", secret)
		}
	}
	if !strings.Contains(logged, "Authorization: [REDACTED]") {
		t.Fatalf("expected redacted Authorization header in log:\n%s", logged)
	}
	if !strings.Contains(logged, "Paypal-Auth-Assertion: [REDACTED]") && !strings.Contains(logged, "PayPal-Auth-Assertion: [REDACTED]") {
		t.Fatalf("expected redacted PayPal-Auth-Assertion header in log:\n%s", logged)
	}
}

func TestClientEmpty2xxResponses(t *testing.T) {
	c, err := NewClient("cid", "csec", "https://paypal.test")
	if err != nil {
		t.Fatal(err)
	}
	c.SetAccessToken("static-tok")
	c.SetHTTPClient(&http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/v2/payments/authorizations/AUTH-204/void":
				return &http.Response{
					StatusCode:    http.StatusNoContent,
					ContentLength: 0,
					Header:        make(http.Header),
					Body:          http.NoBody,
					Request:       r,
				}, nil
			case "/v1/billing/subscriptions/SUB-202/capture":
				// Simulate chunked 202 with unknown length (-1) and empty body (triggers io.EOF on decoder).
				return &http.Response{
					StatusCode:    http.StatusAccepted,
					ContentLength: -1,
					Header:        http.Header{"Content-Type": {"application/json"}},
					Body:          io.NopCloser(bytes.NewReader(nil)),
					Request:       r,
				}, nil
			default:
				return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody, Request: r}, nil
			}
		}),
	})

	auth, err := c.VoidAuthorization(context.Background(), "AUTH-204")
	if err != nil {
		t.Fatalf("VoidAuthorization on 204 should not error (got %v)", err)
	}
	if auth != nil {
		t.Fatalf("VoidAuthorization on 204 should return nil resource, got %+v", auth)
	}

	tx, err := c.CaptureSubscription(context.Background(), "SUB-202", subscriptions.SubscriptionCaptureRequest{
		Amount:      subscriptions.Money{CurrencyCode: "USD", Value: "10.00"},
		CaptureType: subscriptions.SubscriptionCaptureRequestCaptureTypeOUTSTANDINGBALANCE,
		Note:        "Charge balance",
	})
	if err != nil {
		t.Fatalf("CaptureSubscription on chunked empty 202 should not error (got %v)", err)
	}
	if tx != nil {
		t.Fatalf("CaptureSubscription on empty 202 should return nil transaction, got %+v", tx)
	}
}

func TestClientTypedNilPayloadSendsEmptyBody(t *testing.T) {
	var lastBody []byte
	c := handlerClient(t, func(w http.ResponseWriter, r *http.Request) {
		lastBody = nil
		if r.Body != nil {
			lastBody, _ = io.ReadAll(r.Body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"CAP-1","status":"COMPLETED"}`))
	})
	c.SetAccessToken("tok")

	// Typed nil pointer
	var nilReq *payments.CaptureRequest
	capResp, err := c.CaptureAuthorization(context.Background(), "AUTH-1", nilReq)
	if err != nil {
		t.Fatalf("CaptureAuthorization(nil) failed: %v", err)
	}
	if len(lastBody) != 0 {
		t.Fatalf("expected empty body for typed nil pointer, got %q", string(lastBody))
	}
	if capResp.ID == nil || *capResp.ID != "CAP-1" {
		t.Fatalf("unexpected capture response: %+v", capResp)
	}

	// Typed nil slice and typed nil map
	var nilPatch orders.PatchRequest
	req, err := c.NewRequest(context.Background(), http.MethodPatch, c.APIBase()+"/patch", nilPatch)
	if err != nil || req.Body != nil {
		t.Fatalf("expected nil body for typed nil slice, err=%v body=%v", err, req.Body)
	}
	var nilMap map[string]string
	req, err = c.NewRequest(context.Background(), http.MethodPost, c.APIBase()+"/map", nilMap)
	if err != nil || req.Body != nil {
		t.Fatalf("expected nil body for typed nil map, err=%v body=%v", err, req.Body)
	}

	// Non-nil empty slice still encodes as []
	req, err = c.NewRequest(context.Background(), http.MethodPatch, c.APIBase()+"/patch", orders.PatchRequest{})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(req.Body)
	if string(b) != "[]" {
		t.Fatalf("expected [] for non-nil empty slice, got %q", string(b))
	}
}

func TestClientErrorResponseFormatsAndNonJSON(t *testing.T) {
	c := handlerClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1":
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{
				"name": "USER_BUSINESS_ERROR",
				"message": "User business error.",
				"debug_id": "f05063556a338",
				"information_link": "https://developer.paypal.com/docs/api/payments.payouts-batch/#errors",
				"details": [{"field": "SENDER_BATCH_ID", "issue": "Already exists", "link": [{"href": "https://api.paypal.com/v1/payments/payouts/1", "rel": "self", "method": "GET"}]}]
			}`))
		case "/v2":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{
				"name": "INVALID_REQUEST",
				"message": "Request is not well-formed.",
				"debug_id": "dbg-v2",
				"links": [{"href": "https://developer.paypal.com/docs/api/orders/v2/#error", "rel": "information_link"}],
				"details": [{"field": "/intent", "value": "BAD", "location": "body", "issue": "INVALID_PARAMETER_VALUE", "description": "Bad intent", "links": [{"href": "https://example.com", "rel": "help"}]}]
			}`))
		case "/html502":
			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("Paypal-Debug-Id", "hdr-dbg-502")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`<html><body>502 Bad Gateway</body></html>`))
		}
	})
	c.SetAccessToken("tok")

	// v1 error JSON
	req, _ := c.NewRequest(context.Background(), http.MethodPost, c.APIBase()+"/v1", nil)
	err := c.SendWithAuth(req, nil)
	var errResp *ErrorResponse
	if !errors.As(err, &errResp) {
		t.Fatalf("expected *ErrorResponse, got %T: %v", err, err)
	}
	if errResp.StatusCode != 422 || errResp.Name != "USER_BUSINESS_ERROR" || errResp.InformationLink == "" || len(errResp.Details) != 1 || len(errResp.Details[0].Link) != 1 {
		t.Fatalf("unexpected v1 ErrorResponse: %+v", errResp)
	}

	// v2 error JSON + HasIssue helper
	req, _ = c.NewRequest(context.Background(), http.MethodPost, c.APIBase()+"/v2", nil)
	err = c.SendWithAuth(req, nil)
	errResp = nil
	if !errors.As(err, &errResp) {
		t.Fatalf("expected *ErrorResponse, got %T: %v", err, err)
	}
	if errResp.StatusCode != 400 || len(errResp.Links) != 1 || len(errResp.Details) != 1 || errResp.Details[0].Location != "body" || len(errResp.Details[0].Links) != 1 {
		t.Fatalf("unexpected v2 ErrorResponse: %+v", errResp)
	}
	if !errResp.HasIssue("INVALID_PARAMETER_VALUE") || errResp.HasIssue("OTHER") || (*ErrorResponse)(nil).HasIssue("X") {
		t.Fatalf("HasIssue unexpected result on %+v", errResp.Details)
	}

	// Non-JSON HTML 502 must preserve StatusCode, RawBody, and Paypal-Debug-Id header fallback
	req, _ = c.NewRequest(context.Background(), http.MethodGet, c.APIBase()+"/html502", nil)
	err = c.SendWithAuth(req, nil)
	errResp = nil
	if !errors.As(err, &errResp) {
		t.Fatalf("expected *ErrorResponse for HTML 502, got %T: %v", err, err)
	}
	if errResp.StatusCode != http.StatusBadGateway || !strings.Contains(string(errResp.RawBody), "502 Bad Gateway") || errResp.DebugID != "hdr-dbg-502" {
		t.Fatalf("expected preserved 502 status/body/header debug_id, got status=%d debug_id=%q raw=%q", errResp.StatusCode, errResp.DebugID, string(errResp.RawBody))
	}
	if !strings.Contains(errResp.Error(), "502") {
		t.Fatalf("Error() string missing status code: %q", errResp.Error())
	}

	// Nil-safe Error() when receiver or Response is nil, and clean output when Details is empty
	var nilErr *ErrorResponse
	if nilErr.Error() != "<nil>" {
		t.Fatalf("unexpected nil Error(): %q", nilErr.Error())
	}
	bare := &ErrorResponse{StatusCode: 500, Name: "INTERNAL_ERROR", Message: "boom"}
	if s := bare.Error(); !strings.Contains(s, "500") || !strings.Contains(s, "boom") || strings.Contains(s, "[]") {
		t.Fatalf("unexpected bare Error(): %q", s)
	}
}

func TestClientLowLevelSendHelpers(t *testing.T) {
	c := handlerClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/oauth2/token":
			_, _ = w.Write([]byte(`{"access_token":"direct-tok","token_type":"Bearer","expires_in":3600}`))
		case "/basic":
			user, pass, ok := r.BasicAuth()
			if !ok || user != "cid" || pass != "csec" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/binary":
			if r.Header.Get("Accept") != "image/png" {
				w.WriteHeader(http.StatusNotAcceptable)
				return
			}
			_, _ = w.Write([]byte("PNGDATA"))
		}
	})

	// Direct GetAccessToken
	tok, err := c.GetAccessToken(context.Background())
	if err != nil || tok.Token != "direct-tok" || c.Token().Token != "direct-tok" {
		t.Fatalf("GetAccessToken failed: tok=%+v err=%v", tok, err)
	}

	// SendWithBasicAuth
	req, _ := c.NewRequest(context.Background(), http.MethodGet, c.APIBase()+"/basic", nil)
	var out map[string]bool
	if err := c.SendWithBasicAuth(req, &out); err != nil || !out["ok"] {
		t.Fatalf("SendWithBasicAuth failed: out=%+v err=%v", out, err)
	}

	// Custom Accept header preserved & io.Writer streaming target
	binReq, _ := c.NewRequest(context.Background(), http.MethodGet, c.APIBase()+"/binary", nil)
	binReq.Header.Set("Accept", "image/png")
	var raw bytes.Buffer
	if err := c.SendWithAuth(binReq, &raw); err != nil || raw.String() != "PNGDATA" {
		t.Fatalf("SendWithAuth io.Writer failed: raw=%q err=%v", raw.String(), err)
	}

	// Manually constructed request with nil Header and nil request safety
	if err := c.Send(nil, nil); err == nil {
		t.Fatal("expected error for nil request")
	}
	bareReq, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, c.APIBase()+"/basic", nil)
	bareReq.Header = nil
	if err := c.SendWithBasicAuth(bareReq, nil); err != nil {
		t.Fatalf("expected nil req.Header handled cleanly, got %v", err)
	}
}

func TestClientCallOptionsIsolation(t *testing.T) {
	var captured []http.Header
	c := handlerClient(t, func(w http.ResponseWriter, r *http.Request) {
		captured = append(captured, r.Header.Clone())
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"ORD-1","status":"COMPLETED"}`))
	})
	c.SetAccessToken("tok")

	var logBuf bytes.Buffer
	c.SetLog(&logBuf)

	// CaptureOrder sets Prefer: return=representation per-call, plus custom opts.
	_, err := c.CaptureOrder(context.Background(), "ORD-1", nil,
		WithRequestID("idem-1"),
		WithPartnerAttributionID("BN-1"),
		WithAuthAssertion("jwt-1"),
		WithMockResponse("INSTRUMENT_DECLINED"),
		WithHeader("X-Custom", "val"),
	)
	if err != nil {
		t.Fatalf("CaptureOrder failed: %v", err)
	}

	// Subsequent GetOrder must NOT inherit Prefer or any per-call option!
	_, err = c.GetOrder(context.Background(), "ORD-1", nil)
	if err != nil {
		t.Fatalf("GetOrder failed: %v", err)
	}

	if len(captured) != 2 {
		t.Fatalf("expected 2 requests, got %d", len(captured))
	}
	h0, h1 := captured[0], captured[1]
	if h0.Get("Prefer") != "return=representation" ||
		h0.Get("PayPal-Request-Id") != "idem-1" ||
		h0.Get("PayPal-Partner-Attribution-Id") != "BN-1" ||
		h0.Get("PayPal-Auth-Assertion") != "jwt-1" ||
		h0.Get("PayPal-Mock-Response") != `{"mock_application_codes":"INSTRUMENT_DECLINED"}` ||
		h0.Get("X-Custom") != "val" {
		t.Fatalf("first request headers wrong: %+v", h0)
	}
	if h1.Get("Prefer") != "" || h1.Get("PayPal-Request-Id") != "" || h1.Get("X-Custom") != "" {
		t.Fatalf("headers leaked to second request: %+v", h1)
	}
	if logBuf.Len() == 0 {
		t.Fatal("expected request/response log output")
	}

	// Verify caller can override CaptureOrder's default Prefer with WithPreferMinimal().
	_, err = c.CaptureOrder(context.Background(), "ORD-1", nil, WithPreferMinimal())
	if err != nil {
		t.Fatalf("CaptureOrder minimal failed: %v", err)
	}
	if captured[2].Get("Prefer") != "return=minimal" {
		t.Fatalf("expected WithPreferMinimal override, got %q", captured[2].Get("Prefer"))
	}

	// Verify SetReturnRepresentation(true/false) toggles default Prefer cleanly.
	c.SetReturnRepresentation(true)
	if _, err := c.GetOrder(context.Background(), "ORD-1", nil); err != nil {
		t.Fatal(err)
	}
	if captured[3].Get("Prefer") != "return=representation" {
		t.Fatalf("expected return=representation when enabled, got %q", captured[3].Get("Prefer"))
	}
	c.SetReturnRepresentation(false)
	if _, err := c.GetOrder(context.Background(), "ORD-1", nil); err != nil {
		t.Fatal(err)
	}
	if captured[4].Get("Prefer") != "" {
		t.Fatalf("expected empty Prefer after disabling, got %q", captured[4].Get("Prefer"))
	}
}

func TestParseAndFormatPayPalTime(t *testing.T) {
	cases := []struct {
		input string
		want  time.Time
	}{
		{"2024-03-15T10:30:00Z", time.Date(2024, 3, 15, 10, 30, 0, 0, time.UTC)},
		{"2024-03-15T10:30:00.123Z", time.Date(2024, 3, 15, 10, 30, 0, 123_000_000, time.UTC)},
		{"2024-03-15T10:30:00+0000", time.Date(2024, 3, 15, 10, 30, 0, 0, time.UTC)},
		{"2024-03-15T03:30:00-0700", time.Date(2024, 3, 15, 10, 30, 0, 0, time.UTC)},
		{"2024-03-15T10:30:00.500+0000", time.Date(2024, 3, 15, 10, 30, 0, 500_000_000, time.UTC)},
	}
	for _, tc := range cases {
		got, err := ParsePayPalTime(new(tc.input))
		if err != nil {
			t.Fatalf("ParsePayPalTime(%q) error: %v", tc.input, err)
		}
		if !got.Equal(tc.want) {
			t.Fatalf("ParsePayPalTime(%q) = %v, want %v", tc.input, got, tc.want)
		}
	}

	if _, err := ParsePayPalTime(nil); err == nil {
		t.Fatal("expected error for nil timestamp")
	}
	if _, err := ParsePayPalTime(new("")); err == nil {
		t.Fatal("expected error for empty timestamp")
	}
	if _, err := ParsePayPalTime(new("not-a-time")); err == nil {
		t.Fatal("expected error for invalid timestamp")
	}

	loc := time.FixedZone("UTC+2", 2*3600)
	formatted := FormatPayPalTime(time.Date(2024, 3, 15, 12, 30, 0, 0, loc))
	if formatted != "2024-03-15T10:30:00Z" {
		t.Fatalf("FormatPayPalTime = %q, want 2024-03-15T10:30:00Z", formatted)
	}
}

func TestEncodeQueryParams(t *testing.T) {
	if q := encodeQueryParams(nil); q != nil {
		t.Fatalf("expected nil for nil params, got %v", q)
	}
	var typedNil *orders.OrdersGetParams
	if q := encodeQueryParams(typedNil); q != nil {
		t.Fatalf("expected nil for typed nil params, got %v", q)
	}

	// Non-nil pointer to zero values (false, 0) must NOT be omitted.
	p := &subscriptions.PlansListParams{
		ProductID:     new("PROD-1"),
		Page:          new(0),
		PageSize:      new(20),
		TotalRequired: new(false),
	}
	q := encodeQueryParams(p)
	if q.Get("product_id") != "PROD-1" ||
		q.Get("page") != "0" ||
		q.Get("page_size") != "20" ||
		q.Get("total_required") != "false" {
		t.Fatalf("unexpected encoded query params: %v", q)
	}
}

func TestTokenExpirationTime(t *testing.T) {
	var tok TokenResponse
	if err := json.Unmarshal([]byte(`{"access_token":"abc","token_type":"Bearer","expires_in":32400}`), &tok); err != nil {
		t.Fatalf("unmarshal number expires_in: %v", err)
	}
	if tok.ExpiresIn.ToDuration() != 32400*time.Second {
		t.Fatalf("got duration %v, want 32400s", tok.ExpiresIn.ToDuration())
	}

	var tokStr TokenResponse
	if err := json.Unmarshal([]byte(`{"access_token":"abc","token_type":"Bearer","expires_in":"32400"}`), &tokStr); err != nil {
		t.Fatalf("unmarshal quoted expires_in: %v", err)
	}
	if tokStr.ExpiresIn.ToDuration() != 32400*time.Second {
		t.Fatalf("got duration %v, want 32400s", tokStr.ExpiresIn.ToDuration())
	}

	var tokNull TokenResponse
	if err := json.Unmarshal([]byte(`{"access_token":"abc","token_type":"Bearer","expires_in":null}`), &tokNull); err != nil {
		t.Fatalf("unmarshal null expires_in: %v", err)
	}
	if tokNull.ExpiresIn.ToDuration() != 0 {
		t.Fatalf("expected 0 duration for null expires_in, got %v", tokNull.ExpiresIn.ToDuration())
	}

	var zero ExpirationTime
	if zero.ToDuration() != 0 {
		t.Fatal("expected 0 duration for zero ExpirationTime")
	}
}

func TestClientOperationContextAndResponseMeta(t *testing.T) {
	if _, ok := OperationFromContext(context.TODO()); ok {
		t.Fatal("expected false for empty context")
	}

	var seenOps []Operation
	c := handlerClient(t, func(w http.ResponseWriter, r *http.Request) {
		op, ok := OperationFromContext(r.Context())
		if !ok {
			t.Errorf("missing Operation on context for %s %s", r.Method, r.URL.Path)
		}
		seenOps = append(seenOps, op)

		switch r.URL.Path {
		case "/v1/oauth2/token":
			_, _ = w.Write([]byte(`{"access_token":"tok-1","token_type":"Bearer","expires_in":3600}`))
		case "/v2/checkout/orders/ORD-999/capture":
			w.Header().Set("Paypal-Debug-Id", "dbg-cap-200")
			w.Header().Set("X-Extra", "yes")
			_, _ = w.Write([]byte(`{"id":"ORD-999","status":"COMPLETED"}`))
		case "/v2/checkout/orders/ORD-999/trackers/TRK-7":
			w.WriteHeader(http.StatusNoContent)
		default:
			w.Header().Set("Paypal-Debug-Id", "dbg-404")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"name":"RESOURCE_NOT_FOUND","message":"not found"}`))
		}
	})

	var meta ResponseMeta
	if _, err := c.CaptureOrder(context.Background(), "ORD-999", nil, WithResponseMeta(&meta)); err != nil {
		t.Fatalf("CaptureOrder failed: %v", err)
	}
	if meta.StatusCode != http.StatusOK || meta.DebugID != "dbg-cap-200" || meta.Header.Get("X-Extra") != "yes" {
		t.Fatalf("unexpected 2xx ResponseMeta: %+v", meta)
	}

	if err := c.UpdateOrderTracking(context.Background(), "ORD-999", "TRK-7", orders.PatchRequest{{Op: orders.PatchOpReplace, Path: new("/status"), Value: "CANCELLED"}}); err != nil {
		t.Fatalf("UpdateOrderTracking failed: %v", err)
	}

	var errMeta ResponseMeta
	if _, err := c.GetOrder(context.Background(), "MISSING", nil, WithResponseMeta(&errMeta)); err == nil {
		t.Fatal("expected 404 error")
	}
	if errMeta.StatusCode != http.StatusNotFound || errMeta.DebugID != "dbg-404" {
		t.Fatalf("unexpected error ResponseMeta: %+v", errMeta)
	}

	wantOps := []Operation{
		{Name: "GetAccessToken", Method: http.MethodPost, RouteTemplate: "/v1/oauth2/token"},
		{Name: "CaptureOrder", Method: http.MethodPost, RouteTemplate: "/v2/checkout/orders/{id}/capture"},
		{Name: "UpdateOrderTracking", Method: http.MethodPatch, RouteTemplate: "/v2/checkout/orders/{id}/trackers/{tracker_id}"},
		{Name: "GetOrder", Method: http.MethodGet, RouteTemplate: "/v2/checkout/orders/{id}"},
	}
	if len(seenOps) != len(wantOps) {
		t.Fatalf("got %d ops %+v, want %d", len(seenOps), seenOps, len(wantOps))
	}
	for i := range wantOps {
		if seenOps[i] != wantOps[i] {
			t.Fatalf("op[%d] = %+v, want %+v", i, seenOps[i], wantOps[i])
		}
	}
}

func TestErrorResponseRetryableAndRetryAfter(t *testing.T) {
	if (*ErrorResponse)(nil).IsRetryable() || (*ErrorResponse)(nil).RetryAfter() != 0 {
		t.Fatal("nil ErrorResponse should not be retryable")
	}
	for _, code := range []int{408, 429, 500, 502, 503, 504} {
		if !(&ErrorResponse{StatusCode: code}).IsRetryable() {
			t.Fatalf("expected status %d to be retryable", code)
		}
	}
	for _, code := range []int{400, 401, 403, 404, 422} {
		if (&ErrorResponse{StatusCode: code}).IsRetryable() {
			t.Fatalf("expected status %d not to be retryable", code)
		}
	}

	// Delay-seconds format
	eSecs := &ErrorResponse{
		StatusCode: http.StatusTooManyRequests,
		Response:   &http.Response{Header: http.Header{"Retry-After": {"15"}}},
	}
	if got := eSecs.RetryAfter(); got != 15*time.Second {
		t.Fatalf("RetryAfter seconds = %v, want 15s", got)
	}

	// HTTP-date format (future vs past)
	future := time.Now().UTC().Add(30 * time.Second).Truncate(time.Second)
	eDate := &ErrorResponse{
		StatusCode: http.StatusServiceUnavailable,
		Response:   &http.Response{Header: http.Header{"Retry-After": {future.Format(http.TimeFormat)}}},
	}
	if got := eDate.RetryAfter(); got <= 0 || got > 35*time.Second {
		t.Fatalf("RetryAfter future HTTP-date = %v, want (0, 35s]", got)
	}
	past := time.Now().UTC().Add(-10 * time.Second)
	ePast := &ErrorResponse{
		StatusCode: http.StatusServiceUnavailable,
		Response:   &http.Response{Header: http.Header{"Retry-After": {past.Format(http.TimeFormat)}}},
	}
	if got := ePast.RetryAfter(); got != 0 {
		t.Fatalf("RetryAfter past HTTP-date = %v, want 0", got)
	}
	eBad := &ErrorResponse{
		StatusCode: http.StatusTooManyRequests,
		Response:   &http.Response{Header: http.Header{"Retry-After": {"not-a-date"}}},
	}
	if got := eBad.RetryAfter(); got != 0 {
		t.Fatalf("RetryAfter invalid = %v, want 0", got)
	}
}

func TestExpandRouteTemplateErrors(t *testing.T) {
	if _, err := expandRouteTemplate("/v2/orders", []string{"extra"}); err == nil {
		t.Fatal("expected error for unexpected path args on static route")
	}
	if _, err := expandRouteTemplate("/v2/orders/{id}", nil); err == nil {
		t.Fatal("expected error for missing path arg")
	}
	if _, err := expandRouteTemplate("/v2/orders/{id}", []string{"1", "2"}); err == nil {
		t.Fatal("expected error for too many path args")
	}
	if _, err := expandRouteTemplate("/v2/orders/{unclosed", []string{"1"}); err == nil {
		t.Fatal("expected error for malformed route template")
	}
}

func TestClientZeroContentLengthStubResponse(t *testing.T) {
	// Mirrors custom RoundTripper test stubs (e.g. fox-backend's testutil.StubHTTP)
	// that construct &http.Response{StatusCode: 200, Body: ...} without setting
	// ContentLength (leaving it zero-initialized to 0 instead of -1).
	c, err := NewClient("cid", "csec", "https://paypal.test")
	if err != nil {
		t.Fatal(err)
	}
	c.SetHTTPClient(&http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/v1/oauth2/token":
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"access_token":"stub-tok","token_type":"Bearer","expires_in":3600}`)),
					Request:    r,
				}, nil
			case "/v2/checkout/orders/ORD-STUB":
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"id":"ORD-STUB","status":"COMPLETED"}`)),
					Request:    r,
				}, nil
			case "/v2/payments/authorizations/AUTH-NIL/void":
				return &http.Response{
					StatusCode: http.StatusNoContent,
					Header:     make(http.Header),
					Body:       nil,
					Request:    r,
				}, nil
			default:
				return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody, Request: r}, nil
			}
		}),
	})

	o, err := c.GetOrder(context.Background(), "ORD-STUB", nil)
	if err != nil {
		t.Fatalf("GetOrder with zero-ContentLength stub failed: %v", err)
	}
	if o.ID == nil || *o.ID != "ORD-STUB" || o.Status == nil || *o.Status != orders.OrderStatusCOMPLETED {
		t.Fatalf("expected populated Order from zero-ContentLength stub, got %+v", o)
	}

	auth, err := c.VoidAuthorization(context.Background(), "AUTH-NIL")
	if err != nil || auth != nil {
		t.Fatalf("expected (nil, nil) for nil-Body 204 stub, got auth=%+v err=%v", auth, err)
	}
}
