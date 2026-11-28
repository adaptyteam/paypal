package paypal

import (
	"context"
	"net/http"

	"github.com/adaptyteam/paypal/v5/transactions"
)

// ListTransactions searches PayPal transactions within the requested date range.
// Endpoint: GET /v1/reporting/transactions
func (c *Client) ListTransactions(ctx context.Context, params transactions.SearchGetParams, opts ...CallOption) (*transactions.SearchResponse, error) {
	out := &transactions.SearchResponse{}
	if err := c.do(ctx, "ListTransactions", http.MethodGet, "/v1/reporting/transactions", nil, params, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// ListBalances lists all balances for the PayPal account.
// Endpoint: GET /v1/reporting/balances
func (c *Client) ListBalances(ctx context.Context, params *transactions.BalancesGetParams, opts ...CallOption) (*transactions.BalancesResponse, error) {
	out := &transactions.BalancesResponse{}
	if err := c.do(ctx, "ListBalances", http.MethodGet, "/v1/reporting/balances", nil, params, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}
