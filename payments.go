package paypal

import (
	"context"
	"net/http"

	"github.com/adaptyteam/paypal/v5/payments"
)

// GetAuthorization retrieves details for an authorized payment by ID.
// Endpoint: GET /v2/payments/authorizations/{authorization_id}
func (c *Client) GetAuthorization(ctx context.Context, authID string, opts ...CallOption) (*payments.Authorization2, error) {
	out := &payments.Authorization2{}
	if err := c.do(ctx, "GetAuthorization", http.MethodGet, "/v2/payments/authorizations/{authorization_id}", []string{authID}, nil, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// CaptureAuthorization captures an authorized payment (partial or full).
// Endpoint: POST /v2/payments/authorizations/{authorization_id}/capture
func (c *Client) CaptureAuthorization(ctx context.Context, authID string, req *payments.CaptureRequest, opts ...CallOption) (*payments.Capture2, error) {
	out := &payments.Capture2{}
	if err := c.do(ctx, "CaptureAuthorization", http.MethodPost, "/v2/payments/authorizations/{authorization_id}/capture", []string{authID}, nil, req, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// VoidAuthorization voids (cancels) an authorized payment.
// PayPal returns 204 No Content by default (in which case this method returns
// nil, nil), or 200 OK with the Authorization2 body when
// Prefer: return=representation is requested.
// Endpoint: POST /v2/payments/authorizations/{authorization_id}/void
func (c *Client) VoidAuthorization(ctx context.Context, authID string, opts ...CallOption) (*payments.Authorization2, error) {
	out := &payments.Authorization2{}
	decoded, err := c.doOptional(ctx, "VoidAuthorization", http.MethodPost, "/v2/payments/authorizations/{authorization_id}/void", []string{authID}, nil, nil, out, opts...)
	if err != nil {
		return nil, err
	}
	if !decoded {
		return nil, nil
	}
	return out, nil
}

// ReauthorizeAuthorization reauthorizes an authorized PayPal account payment.
// Endpoint: POST /v2/payments/authorizations/{authorization_id}/reauthorize
func (c *Client) ReauthorizeAuthorization(ctx context.Context, authID string, req *payments.ReauthorizeRequest, opts ...CallOption) (*payments.Authorization2, error) {
	out := &payments.Authorization2{}
	if err := c.do(ctx, "ReauthorizeAuthorization", http.MethodPost, "/v2/payments/authorizations/{authorization_id}/reauthorize", []string{authID}, nil, req, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// GetCapture retrieves details for a captured payment by ID.
// Endpoint: GET /v2/payments/captures/{capture_id}
func (c *Client) GetCapture(ctx context.Context, captureID string, opts ...CallOption) (*payments.Capture2, error) {
	out := &payments.Capture2{}
	if err := c.do(ctx, "GetCapture", http.MethodGet, "/v2/payments/captures/{capture_id}", []string{captureID}, nil, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// RefundCapture refunds a captured payment (partial or full).
// Endpoint: POST /v2/payments/captures/{capture_id}/refund
func (c *Client) RefundCapture(ctx context.Context, captureID string, req *payments.RefundRequest, opts ...CallOption) (*payments.Refund, error) {
	out := &payments.Refund{}
	if err := c.do(ctx, "RefundCapture", http.MethodPost, "/v2/payments/captures/{capture_id}/refund", []string{captureID}, nil, req, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// GetRefund retrieves details for a refund by ID.
// Endpoint: GET /v2/payments/refunds/{refund_id}
func (c *Client) GetRefund(ctx context.Context, refundID string, opts ...CallOption) (*payments.Refund, error) {
	out := &payments.Refund{}
	if err := c.do(ctx, "GetRefund", http.MethodGet, "/v2/payments/refunds/{refund_id}", []string{refundID}, nil, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}
