package paypal

import (
	"context"
	"net/http"

	"github.com/adaptyteam/paypal/v5/subscriptions"
)

// --- Billing Plans ---

// CreateSubscriptionPlan creates a billing plan.
// Endpoint: POST /v1/billing/plans
func (c *Client) CreateSubscriptionPlan(ctx context.Context, req subscriptions.PlanRequestPOST, opts ...CallOption) (*subscriptions.Plan, error) {
	out := &subscriptions.Plan{}
	if err := c.do(ctx, "CreateSubscriptionPlan", http.MethodPost, "/v1/billing/plans", nil, nil, req, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// GetSubscriptionPlan retrieves details for a billing plan by ID.
// Endpoint: GET /v1/billing/plans/{id}
func (c *Client) GetSubscriptionPlan(ctx context.Context, planID string, opts ...CallOption) (*subscriptions.Plan, error) {
	out := &subscriptions.Plan{}
	if err := c.do(ctx, "GetSubscriptionPlan", http.MethodGet, "/v1/billing/plans/{id}", []string{planID}, nil, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateSubscriptionPlan applies JSON Patch operations to a billing plan.
// Endpoint: PATCH /v1/billing/plans/{id}
func (c *Client) UpdateSubscriptionPlan(ctx context.Context, planID string, patch subscriptions.PatchRequest, opts ...CallOption) error {
	return c.do(ctx, "UpdateSubscriptionPlan", http.MethodPatch, "/v1/billing/plans/{id}", []string{planID}, nil, patch, nil, opts...)
}

// ListSubscriptionPlans lists billing plans.
// Endpoint: GET /v1/billing/plans
func (c *Client) ListSubscriptionPlans(ctx context.Context, params *subscriptions.PlansListParams, opts ...CallOption) (*subscriptions.PlanCollection, error) {
	out := &subscriptions.PlanCollection{}
	if err := c.do(ctx, "ListSubscriptionPlans", http.MethodGet, "/v1/billing/plans", nil, params, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// ActivateSubscriptionPlan activates a billing plan.
// Endpoint: POST /v1/billing/plans/{id}/activate
func (c *Client) ActivateSubscriptionPlan(ctx context.Context, planID string, opts ...CallOption) error {
	return c.do(ctx, "ActivateSubscriptionPlan", http.MethodPost, "/v1/billing/plans/{id}/activate", []string{planID}, nil, nil, nil, opts...)
}

// DeactivateSubscriptionPlan deactivates a billing plan.
// Endpoint: POST /v1/billing/plans/{id}/deactivate
func (c *Client) DeactivateSubscriptionPlan(ctx context.Context, planID string, opts ...CallOption) error {
	return c.do(ctx, "DeactivateSubscriptionPlan", http.MethodPost, "/v1/billing/plans/{id}/deactivate", []string{planID}, nil, nil, nil, opts...)
}

// UpdateSubscriptionPlanPricing updates pricing schemes for a billing plan.
// Endpoint: POST /v1/billing/plans/{id}/update-pricing-schemes
func (c *Client) UpdateSubscriptionPlanPricing(ctx context.Context, planID string, req subscriptions.UpdatePricingSchemesListRequest, opts ...CallOption) error {
	return c.do(ctx, "UpdateSubscriptionPlanPricing", http.MethodPost, "/v1/billing/plans/{id}/update-pricing-schemes", []string{planID}, nil, req, nil, opts...)
}

// --- Subscriptions ---

// CreateSubscription creates a subscription.
// By default it requests `Prefer: return=representation` for this request only;
// callers may override via WithPreferMinimal().
// Endpoint: POST /v1/billing/subscriptions
func (c *Client) CreateSubscription(ctx context.Context, req subscriptions.SubscriptionRequestPost, opts ...CallOption) (*subscriptions.Subscription, error) {
	out := &subscriptions.Subscription{}
	if err := c.do(ctx, "CreateSubscription", http.MethodPost, "/v1/billing/subscriptions", nil, nil, req, out, withDefaultPreferRepresentation(opts)...); err != nil {
		return nil, err
	}
	return out, nil
}

// GetSubscription retrieves details for a subscription by ID.
// Endpoint: GET /v1/billing/subscriptions/{id}
func (c *Client) GetSubscription(ctx context.Context, subscriptionID string, params *subscriptions.SubscriptionsGetParams, opts ...CallOption) (*subscriptions.Subscription, error) {
	out := &subscriptions.Subscription{}
	if err := c.do(ctx, "GetSubscription", http.MethodGet, "/v1/billing/subscriptions/{id}", []string{subscriptionID}, params, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateSubscription applies JSON Patch operations to a subscription.
// Endpoint: PATCH /v1/billing/subscriptions/{id}
func (c *Client) UpdateSubscription(ctx context.Context, subscriptionID string, patch subscriptions.PatchRequest, opts ...CallOption) error {
	return c.do(ctx, "UpdateSubscription", http.MethodPatch, "/v1/billing/subscriptions/{id}", []string{subscriptionID}, nil, patch, nil, opts...)
}

// ActivateSubscription activates a suspended subscription.
// Endpoint: POST /v1/billing/subscriptions/{id}/activate
func (c *Client) ActivateSubscription(ctx context.Context, subscriptionID string, req *subscriptions.SubscriptionActivateRequest, opts ...CallOption) error {
	return c.do(ctx, "ActivateSubscription", http.MethodPost, "/v1/billing/subscriptions/{id}/activate", []string{subscriptionID}, nil, req, nil, opts...)
}

// CancelSubscription cancels a subscription.
// Endpoint: POST /v1/billing/subscriptions/{id}/cancel
func (c *Client) CancelSubscription(ctx context.Context, subscriptionID string, req subscriptions.SubscriptionCancelRequest, opts ...CallOption) error {
	return c.do(ctx, "CancelSubscription", http.MethodPost, "/v1/billing/subscriptions/{id}/cancel", []string{subscriptionID}, nil, req, nil, opts...)
}

// SuspendSubscription suspends a subscription.
// Endpoint: POST /v1/billing/subscriptions/{id}/suspend
func (c *Client) SuspendSubscription(ctx context.Context, subscriptionID string, req subscriptions.SubscriptionSuspendRequest, opts ...CallOption) error {
	return c.do(ctx, "SuspendSubscription", http.MethodPost, "/v1/billing/subscriptions/{id}/suspend", []string{subscriptionID}, nil, req, nil, opts...)
}

// CaptureSubscription captures an authorized payment from the subscriber on the
// subscription. PayPal returns 200 OK with a Transaction or 202 Accepted with an
// empty body for asynchronous capture (in which case this method returns nil, nil).
// Endpoint: POST /v1/billing/subscriptions/{id}/capture
func (c *Client) CaptureSubscription(ctx context.Context, subscriptionID string, req subscriptions.SubscriptionCaptureRequest, opts ...CallOption) (*subscriptions.Transaction, error) {
	out := &subscriptions.Transaction{}
	decoded, err := c.doOptional(ctx, "CaptureSubscription", http.MethodPost, "/v1/billing/subscriptions/{id}/capture", []string{subscriptionID}, nil, req, out, opts...)
	if err != nil {
		return nil, err
	}
	if !decoded {
		return nil, nil
	}
	return out, nil
}

// ReviseSubscription updates the plan, quantity, or shipping of a subscription.
// Endpoint: POST /v1/billing/subscriptions/{id}/revise
func (c *Client) ReviseSubscription(ctx context.Context, subscriptionID string, req subscriptions.SubscriptionReviseRequest, opts ...CallOption) (*subscriptions.SubscriptionReviseResponse, error) {
	out := &subscriptions.SubscriptionReviseResponse{}
	if err := c.do(ctx, "ReviseSubscription", http.MethodPost, "/v1/billing/subscriptions/{id}/revise", []string{subscriptionID}, nil, req, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// ListSubscriptionTransactions lists transactions for a subscription within a time range.
// Endpoint: GET /v1/billing/subscriptions/{id}/transactions
func (c *Client) ListSubscriptionTransactions(ctx context.Context, subscriptionID string, params subscriptions.SubscriptionsTransactionsParams, opts ...CallOption) (*subscriptions.TransactionsList, error) {
	out := &subscriptions.TransactionsList{}
	if err := c.do(ctx, "ListSubscriptionTransactions", http.MethodGet, "/v1/billing/subscriptions/{id}/transactions", []string{subscriptionID}, params, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}
