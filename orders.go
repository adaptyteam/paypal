package paypal

import (
	"context"
	"net/http"

	"github.com/adaptyteam/paypal/v5/orders"
)

// GetOrder retrieves order details by ID.
// Endpoint: GET /v2/checkout/orders/{id}
func (c *Client) GetOrder(ctx context.Context, orderID string, params *orders.OrdersGetParams, opts ...CallOption) (*orders.Order, error) {
	out := &orders.Order{}
	if err := c.do(ctx, "GetOrder", http.MethodGet, "/v2/checkout/orders/{id}", []string{orderID}, params, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// CreateOrder creates an order.
// Endpoint: POST /v2/checkout/orders
func (c *Client) CreateOrder(ctx context.Context, req orders.OrderRequest, opts ...CallOption) (*orders.Order, error) {
	out := &orders.Order{}
	if err := c.do(ctx, "CreateOrder", http.MethodPost, "/v2/checkout/orders", nil, nil, req, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateOrder applies JSON Patch operations to an order.
// Endpoint: PATCH /v2/checkout/orders/{id}
func (c *Client) UpdateOrder(ctx context.Context, orderID string, patch orders.PatchRequest, opts ...CallOption) error {
	return c.do(ctx, "UpdateOrder", http.MethodPatch, "/v2/checkout/orders/{id}", []string{orderID}, nil, patch, nil, opts...)
}

// ConfirmOrderPaymentSource confirms the payer's intent to pay for an order
// with the provided payment source.
// Endpoint: POST /v2/checkout/orders/{id}/confirm-payment-source
func (c *Client) ConfirmOrderPaymentSource(ctx context.Context, orderID string, req orders.ConfirmOrderRequest, opts ...CallOption) (*orders.Order, error) {
	out := &orders.Order{}
	if err := c.do(ctx, "ConfirmOrderPaymentSource", http.MethodPost, "/v2/checkout/orders/{id}/confirm-payment-source", []string{orderID}, nil, req, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// AuthorizeOrder authorizes payment for an order.
// Endpoint: POST /v2/checkout/orders/{id}/authorize
func (c *Client) AuthorizeOrder(ctx context.Context, orderID string, req *orders.OrderAuthorizeRequest, opts ...CallOption) (*orders.OrderAuthorizeResponse, error) {
	out := &orders.OrderAuthorizeResponse{}
	if err := c.do(ctx, "AuthorizeOrder", http.MethodPost, "/v2/checkout/orders/{id}/authorize", []string{orderID}, nil, req, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// CaptureOrder captures payment for an order.
// By default it requests `Prefer: return=representation` for this request only
// (without mutating shared Client state); callers may override via WithPreferMinimal().
// Endpoint: POST /v2/checkout/orders/{id}/capture
func (c *Client) CaptureOrder(ctx context.Context, orderID string, req *orders.OrderCaptureRequest, opts ...CallOption) (*orders.Order, error) {
	out := &orders.Order{}
	if err := c.do(ctx, "CaptureOrder", http.MethodPost, "/v2/checkout/orders/{id}/capture", []string{orderID}, nil, req, out, withDefaultPreferRepresentation(opts)...); err != nil {
		return nil, err
	}
	return out, nil
}

// AddOrderTracking adds shipment tracking information to an order.
// Endpoint: POST /v2/checkout/orders/{id}/track
func (c *Client) AddOrderTracking(ctx context.Context, orderID string, req orders.OrderTrackerRequest, opts ...CallOption) (*orders.Order, error) {
	out := &orders.Order{}
	if err := c.do(ctx, "AddOrderTracking", http.MethodPost, "/v2/checkout/orders/{id}/track", []string{orderID}, nil, req, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateOrderTracking updates or cancels tracking information for an order tracker.
// Endpoint: PATCH /v2/checkout/orders/{id}/trackers/{tracker_id}
func (c *Client) UpdateOrderTracking(ctx context.Context, orderID, trackerID string, patch orders.PatchRequest, opts ...CallOption) error {
	return c.do(ctx, "UpdateOrderTracking", http.MethodPatch, "/v2/checkout/orders/{id}/trackers/{tracker_id}", []string{orderID, trackerID}, nil, patch, nil, opts...)
}
