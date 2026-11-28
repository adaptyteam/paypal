package paypal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/adaptyteam/paypal/v5/webhooks"
)

const maxWebhookBodyBytes = 5 << 20 // 5 MiB cap on untrusted incoming webhook bodies

// ErrWebhookSignatureInvalid is returned by VerifyWebhook when PayPal's
// signature verification endpoint reports a status other than SUCCESS.
var ErrWebhookSignatureInvalid = errors.New("paypal: webhook signature verification failed")

// Common PayPal webhook event type constants.
const (
	// Checkout Orders
	EventCheckoutOrderApproved  = "CHECKOUT.ORDER.APPROVED"
	EventCheckoutOrderCompleted = "CHECKOUT.ORDER.COMPLETED"
	EventCheckoutOrderDeclined  = "CHECKOUT.ORDER.DECLINED"
	EventCheckoutOrderSaved     = "CHECKOUT.ORDER.SAVED"
	EventCheckoutOrderVoided    = "CHECKOUT.ORDER.VOIDED"

	// Payments (Authorizations, Captures, Sales)
	EventPaymentAuthorizationCreated = "PAYMENT.AUTHORIZATION.CREATED"
	EventPaymentAuthorizationVoided  = "PAYMENT.AUTHORIZATION.VOIDED"
	EventPaymentCaptureCompleted     = "PAYMENT.CAPTURE.COMPLETED"
	EventPaymentCaptureDeclined      = "PAYMENT.CAPTURE.DECLINED"
	EventPaymentCaptureDenied        = "PAYMENT.CAPTURE.DENIED"
	EventPaymentCapturePending       = "PAYMENT.CAPTURE.PENDING"
	EventPaymentCaptureRefunded      = "PAYMENT.CAPTURE.REFUNDED"
	EventPaymentCaptureReversed      = "PAYMENT.CAPTURE.REVERSED"
	EventPaymentSaleCompleted        = "PAYMENT.SALE.COMPLETED"
	EventPaymentSaleDenied           = "PAYMENT.SALE.DENIED"
	EventPaymentSalePending          = "PAYMENT.SALE.PENDING"
	EventPaymentSaleRefunded         = "PAYMENT.SALE.REFUNDED"
	EventPaymentSaleReversed         = "PAYMENT.SALE.REVERSED"

	// Billing Subscriptions
	EventBillingSubscriptionCreated       = "BILLING.SUBSCRIPTION.CREATED"
	EventBillingSubscriptionActivated     = "BILLING.SUBSCRIPTION.ACTIVATED"
	EventBillingSubscriptionUpdated       = "BILLING.SUBSCRIPTION.UPDATED"
	EventBillingSubscriptionExpired       = "BILLING.SUBSCRIPTION.EXPIRED"
	EventBillingSubscriptionCancelled     = "BILLING.SUBSCRIPTION.CANCELLED"
	EventBillingSubscriptionSuspended     = "BILLING.SUBSCRIPTION.SUSPENDED"
	EventBillingSubscriptionReActivated   = "BILLING.SUBSCRIPTION.RE-ACTIVATED"
	EventBillingSubscriptionRenewed       = "BILLING.SUBSCRIPTION.RENEWED"
	EventBillingSubscriptionPaymentFailed = "BILLING.SUBSCRIPTION.PAYMENT.FAILED"

	// Customer Disputes
	EventCustomerDisputeCreated  = "CUSTOMER.DISPUTE.CREATED"
	EventCustomerDisputeUpdated  = "CUSTOMER.DISPUTE.UPDATED"
	EventCustomerDisputeResolved = "CUSTOMER.DISPUTE.RESOLVED"

	// Vault Payment Tokens
	EventVaultPaymentTokenCreated           = "VAULT.PAYMENT-TOKEN.CREATED"
	EventVaultPaymentTokenUpdated           = "VAULT.PAYMENT-TOKEN.UPDATED"
	EventVaultPaymentTokenDeleted           = "VAULT.PAYMENT-TOKEN.DELETED"
	EventVaultPaymentTokenDeletionInitiated = "VAULT.PAYMENT-TOKEN.DELETION-INITIATED"

	// Merchant Onboarding
	EventMerchantOnboardingCompleted   = "MERCHANT.ONBOARDING.COMPLETED"
	EventMerchantPartnerConsentRevoked = "MERCHANT.PARTNER-CONSENT.REVOKED"
)

// RawWebhookEvent represents a PayPal webhook event envelope whose Resource
// field is preserved as raw json.RawMessage so callers can decode it directly
// into a strongly typed subpackage struct (such as payments.Capture2,
// orders.Order, subscriptions.Subscription, or vault.PaymentTokenResponse)
// without lossy round-tripping through map[string]any.
type RawWebhookEvent struct {
	ID              string                       `json:"id,omitempty"`
	CreateTime      string                       `json:"create_time,omitempty"`
	ResourceType    string                       `json:"resource_type,omitempty"`
	EventVersion    string                       `json:"event_version,omitempty"`
	EventType       string                       `json:"event_type,omitempty"`
	Summary         string                       `json:"summary,omitempty"`
	ResourceVersion string                       `json:"resource_version,omitempty"`
	Resource        json.RawMessage              `json:"resource,omitempty"`
	Links           webhooks.LinkDescriptionList `json:"links,omitempty"`
}

// ParseWebhookEvent decodes a raw PayPal webhook JSON payload into a
// RawWebhookEvent, keeping Resource as raw JSON for typed decoding via
// DecodeWebhookResource.
func ParseWebhookEvent(rawBody []byte) (*RawWebhookEvent, error) {
	if len(rawBody) == 0 {
		return nil, errors.New("paypal: empty webhook payload")
	}
	var ev RawWebhookEvent
	if err := json.Unmarshal(rawBody, &ev); err != nil {
		return nil, err
	}
	return &ev, nil
}

// DecodeWebhookResource unmarshals the Resource payload of a RawWebhookEvent
// directly into target Go type T (for example, payments.Capture2 or orders.Order).
func DecodeWebhookResource[T any](ev *RawWebhookEvent) (T, error) {
	var zero T
	if ev == nil {
		return zero, errors.New("paypal: nil webhook event")
	}
	trimmed := bytes.TrimSpace(ev.Resource)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return zero, errors.New("paypal: webhook event has empty resource")
	}
	var out T
	if err := json.Unmarshal(trimmed, &out); err != nil {
		return zero, err
	}
	return out, nil
}

// CreateWebhook subscribes a webhook listener URL to PayPal events.
// Endpoint: POST /v1/notifications/webhooks
func (c *Client) CreateWebhook(ctx context.Context, req webhooks.Webhook, opts ...CallOption) (*webhooks.Webhook, error) {
	out := &webhooks.Webhook{}
	if err := c.do(ctx, "CreateWebhook", http.MethodPost, "/v1/notifications/webhooks", nil, nil, req, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// GetWebhook retrieves details for a webhook by ID.
// Endpoint: GET /v1/notifications/webhooks/{webhook_id}
func (c *Client) GetWebhook(ctx context.Context, webhookID string, opts ...CallOption) (*webhooks.Webhook, error) {
	out := &webhooks.Webhook{}
	if err := c.do(ctx, "GetWebhook", http.MethodGet, "/v1/notifications/webhooks/{webhook_id}", []string{webhookID}, nil, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateWebhook applies JSON Patch operations to a webhook.
// Endpoint: PATCH /v1/notifications/webhooks/{webhook_id}
func (c *Client) UpdateWebhook(ctx context.Context, webhookID string, patch webhooks.PatchRequest, opts ...CallOption) (*webhooks.Webhook, error) {
	out := &webhooks.Webhook{}
	if err := c.do(ctx, "UpdateWebhook", http.MethodPatch, "/v1/notifications/webhooks/{webhook_id}", []string{webhookID}, nil, patch, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// ListWebhooks lists webhooks for an app or account.
// Endpoint: GET /v1/notifications/webhooks
func (c *Client) ListWebhooks(ctx context.Context, params *webhooks.WebhooksListParams, opts ...CallOption) (*webhooks.WebhookList, error) {
	out := &webhooks.WebhookList{}
	if err := c.do(ctx, "ListWebhooks", http.MethodGet, "/v1/notifications/webhooks", nil, params, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// DeleteWebhook deletes a webhook by ID.
// Endpoint: DELETE /v1/notifications/webhooks/{webhook_id}
func (c *Client) DeleteWebhook(ctx context.Context, webhookID string, opts ...CallOption) error {
	return c.do(ctx, "DeleteWebhook", http.MethodDelete, "/v1/notifications/webhooks/{webhook_id}", []string{webhookID}, nil, nil, nil, opts...)
}

// ListWebhookEventTypes lists event subscriptions for a specific webhook.
// Endpoint: GET /v1/notifications/webhooks/{webhook_id}/event-types
func (c *Client) ListWebhookEventTypes(ctx context.Context, webhookID string, opts ...CallOption) (*webhooks.EventTypeList, error) {
	out := &webhooks.EventTypeList{}
	if err := c.do(ctx, "ListWebhookEventTypes", http.MethodGet, "/v1/notifications/webhooks/{webhook_id}/event-types", []string{webhookID}, nil, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// GetWebhookEventTypes lists all available webhook event types.
// Endpoint: GET /v1/notifications/webhooks-event-types
func (c *Client) GetWebhookEventTypes(ctx context.Context, opts ...CallOption) (*webhooks.EventTypeList, error) {
	out := &webhooks.EventTypeList{}
	if err := c.do(ctx, "GetWebhookEventTypes", http.MethodGet, "/v1/notifications/webhooks-event-types", nil, nil, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// ListWebhookEvents lists webhook event notifications.
// Endpoint: GET /v1/notifications/webhooks-events
func (c *Client) ListWebhookEvents(ctx context.Context, params *webhooks.WebhooksEventsListParams, opts ...CallOption) (*webhooks.EventList, error) {
	out := &webhooks.EventList{}
	if err := c.do(ctx, "ListWebhookEvents", http.MethodGet, "/v1/notifications/webhooks-events", nil, params, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// GetWebhookEvent retrieves details for a webhook event notification by ID.
// Endpoint: GET /v1/notifications/webhooks-events/{event_id}
func (c *Client) GetWebhookEvent(ctx context.Context, eventID string, opts ...CallOption) (*webhooks.Event, error) {
	out := &webhooks.Event{}
	if err := c.do(ctx, "GetWebhookEvent", http.MethodGet, "/v1/notifications/webhooks-events/{event_id}", []string{eventID}, nil, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// ResendWebhookEvent resends a webhook event notification by ID.
// Endpoint: POST /v1/notifications/webhooks-events/{event_id}/resend
func (c *Client) ResendWebhookEvent(ctx context.Context, eventID string, req *webhooks.EventResend, opts ...CallOption) (*webhooks.Event, error) {
	out := &webhooks.Event{}
	if err := c.do(ctx, "ResendWebhookEvent", http.MethodPost, "/v1/notifications/webhooks-events/{event_id}/resend", []string{eventID}, nil, req, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// SimulateWebhookEvent simulates a webhook event for testing.
// Endpoint: POST /v1/notifications/simulate-event
func (c *Client) SimulateWebhookEvent(ctx context.Context, req webhooks.SimulateEvent, opts ...CallOption) (*webhooks.Event, error) {
	out := &webhooks.Event{}
	if err := c.do(ctx, "SimulateWebhookEvent", http.MethodPost, "/v1/notifications/simulate-event", nil, nil, req, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// VerifyWebhook verifies a PayPal webhook signature from raw payload bytes and
// HTTP headers, fails with ErrWebhookSignatureInvalid unless PayPal responds
// with verification_status == SUCCESS, and parses rawBody into a
// *RawWebhookEvent in one call so callers cannot accidentally ignore FAILURE
// or read req.Body twice.
// Endpoint: POST /v1/notifications/verify-webhook-signature
func (c *Client) VerifyWebhook(ctx context.Context, rawBody []byte, headers http.Header, webhookID string, opts ...CallOption) (*RawWebhookEvent, error) {
	resp, err := c.VerifyWebhookSignaturePayload(ctx, rawBody, headers, webhookID, opts...)
	if err != nil {
		return nil, err
	}
	if !resp.IsSuccess() {
		return nil, ErrWebhookSignatureInvalid
	}
	return ParseWebhookEvent(rawBody)
}

// VerifyWebhookSignature verifies the cryptographic signature of an incoming
// PayPal webhook HTTP request. The request body read is capped at 5 MiB to
// protect against unbounded allocations on untrusted traffic, restored so
// callers may decode it afterward, and forwarded verbatim as json.RawMessage
// so key order and unknown fields are preserved for PayPal's signature check.
// Endpoint: POST /v1/notifications/verify-webhook-signature
func (c *Client) VerifyWebhookSignature(ctx context.Context, httpReq *http.Request, webhookID string, opts ...CallOption) (*webhooks.VerifyWebhookSignatureResponse, error) {
	if httpReq == nil || httpReq.Body == nil {
		return nil, errors.New("paypal: cannot verify webhook for HTTP request with empty body")
	}

	bodyBytes, err := io.ReadAll(io.LimitReader(httpReq.Body, maxWebhookBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(bodyBytes) > maxWebhookBodyBytes {
		return nil, fmt.Errorf("paypal: webhook payload exceeds maximum size of %d bytes", maxWebhookBodyBytes)
	}
	httpReq.Body = io.NopCloser(bytes.NewReader(bodyBytes))

	return c.VerifyWebhookSignaturePayload(ctx, bodyBytes, httpReq.Header, webhookID, opts...)
}

// VerifyWebhookSignaturePayload verifies a PayPal webhook signature from raw
// payload bytes and HTTP headers without requiring an *http.Request.
// Endpoint: POST /v1/notifications/verify-webhook-signature
func (c *Client) VerifyWebhookSignaturePayload(ctx context.Context, rawBody []byte, headers http.Header, webhookID string, opts ...CallOption) (*webhooks.VerifyWebhookSignatureResponse, error) {
	if err := requireID("webhookID", webhookID); err != nil {
		return nil, err
	}
	if len(rawBody) == 0 {
		return nil, errors.New("paypal: cannot verify webhook with empty payload")
	}

	authAlgo := headers.Get("PAYPAL-AUTH-ALGO")
	certURL := headers.Get("PAYPAL-CERT-URL")
	transmissionID := headers.Get("PAYPAL-TRANSMISSION-ID")
	transmissionSig := headers.Get("PAYPAL-TRANSMISSION-SIG")
	transmissionTime := headers.Get("PAYPAL-TRANSMISSION-TIME")
	for _, h := range []struct {
		name, val string
	}{
		{"PAYPAL-AUTH-ALGO", authAlgo},
		{"PAYPAL-CERT-URL", certURL},
		{"PAYPAL-TRANSMISSION-ID", transmissionID},
		{"PAYPAL-TRANSMISSION-SIG", transmissionSig},
		{"PAYPAL-TRANSMISSION-TIME", transmissionTime},
	} {
		if h.val == "" {
			return nil, fmt.Errorf("paypal: missing required webhook header %s", h.name)
		}
	}

	// Keep an internal raw wire struct rather than decoding/re-encoding through
	// webhooks.Event (whose Resource is map[string]any), which could alter JSON
	// formatting or drop fields and cause PayPal signature verification to fail.
	payload := struct {
		AuthAlgo         string          `json:"auth_algo"`
		CertURL          string          `json:"cert_url"`
		TransmissionID   string          `json:"transmission_id"`
		TransmissionSig  string          `json:"transmission_sig"`
		TransmissionTime string          `json:"transmission_time"`
		WebhookID        string          `json:"webhook_id"`
		WebhookEvent     json.RawMessage `json:"webhook_event"`
	}{
		AuthAlgo:         authAlgo,
		CertURL:          certURL,
		TransmissionID:   transmissionID,
		TransmissionSig:  transmissionSig,
		TransmissionTime: transmissionTime,
		WebhookID:        webhookID,
		WebhookEvent:     json.RawMessage(rawBody),
	}

	out := &webhooks.VerifyWebhookSignatureResponse{}
	if err := c.do(ctx, "VerifyWebhookSignature", http.MethodPost, "/v1/notifications/verify-webhook-signature", nil, nil, payload, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}
