package paypal

import (
	"context"
	"net/http"

	"github.com/adaptyteam/paypal/v5/payouts"
)

// CreatePayout creates a batch payout.
// Endpoint: POST /v1/payments/payouts
func (c *Client) CreatePayout(ctx context.Context, req payouts.CreatePayoutRequest, opts ...CallOption) (*payouts.Payout, error) {
	out := &payouts.Payout{}
	if err := c.do(ctx, "CreatePayout", http.MethodPost, "/v1/payments/payouts", nil, nil, req, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// GetPayout retrieves the latest status of a batch payout by ID.
// Endpoint: GET /v1/payments/payouts/{id}
func (c *Client) GetPayout(ctx context.Context, payoutBatchID string, params *payouts.PayoutsGetParams, opts ...CallOption) (*payouts.PayoutBatch, error) {
	out := &payouts.PayoutBatch{}
	if err := c.do(ctx, "GetPayout", http.MethodGet, "/v1/payments/payouts/{id}", []string{payoutBatchID}, params, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// GetPayoutItem retrieves details for a payout item by ID.
// Endpoint: GET /v1/payments/payouts-item/{payout_item_id}
func (c *Client) GetPayoutItem(ctx context.Context, payoutItemID string, opts ...CallOption) (*payouts.PayoutItem, error) {
	out := &payouts.PayoutItem{}
	if err := c.do(ctx, "GetPayoutItem", http.MethodGet, "/v1/payments/payouts-item/{payout_item_id}", []string{payoutItemID}, nil, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// CancelPayoutItem cancels an unclaimed payout item by ID.
// Endpoint: POST /v1/payments/payouts-item/{payout_item_id}/cancel
func (c *Client) CancelPayoutItem(ctx context.Context, payoutItemID string, opts ...CallOption) (*payouts.PayoutItem, error) {
	out := &payouts.PayoutItem{}
	if err := c.do(ctx, "CancelPayoutItem", http.MethodPost, "/v1/payments/payouts-item/{payout_item_id}/cancel", []string{payoutItemID}, nil, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}
