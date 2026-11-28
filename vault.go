package paypal

import (
	"context"
	"net/http"

	"github.com/adaptyteam/paypal/v5/vault"
)

// CreatePaymentToken creates a vaulted payment method token from a setup token
// or payment source.
// Endpoint: POST /v3/vault/payment-tokens
func (c *Client) CreatePaymentToken(ctx context.Context, req vault.PaymentTokenRequest, opts ...CallOption) (*vault.PaymentTokenResponse, error) {
	out := &vault.PaymentTokenResponse{}
	if err := c.do(ctx, "CreatePaymentToken", http.MethodPost, "/v3/vault/payment-tokens", nil, nil, req, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// GetPaymentToken retrieves a vaulted payment method token by ID.
// Endpoint: GET /v3/vault/payment-tokens/{id}
func (c *Client) GetPaymentToken(ctx context.Context, tokenID string, opts ...CallOption) (*vault.PaymentTokenResponse, error) {
	out := &vault.PaymentTokenResponse{}
	if err := c.do(ctx, "GetPaymentToken", http.MethodGet, "/v3/vault/payment-tokens/{id}", []string{tokenID}, nil, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// ListPaymentTokens lists all vaulted payment method tokens for a customer.
// Endpoint: GET /v3/vault/payment-tokens
func (c *Client) ListPaymentTokens(ctx context.Context, params vault.CustomerPaymentTokensGetParams, opts ...CallOption) (*vault.CustomerVaultPaymentTokensResponse, error) {
	out := &vault.CustomerVaultPaymentTokensResponse{}
	if err := c.do(ctx, "ListPaymentTokens", http.MethodGet, "/v3/vault/payment-tokens", nil, params, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// DeletePaymentToken deletes a vaulted payment method token by ID.
// Endpoint: DELETE /v3/vault/payment-tokens/{id}
func (c *Client) DeletePaymentToken(ctx context.Context, tokenID string, opts ...CallOption) error {
	return c.do(ctx, "DeletePaymentToken", http.MethodDelete, "/v3/vault/payment-tokens/{id}", []string{tokenID}, nil, nil, nil, opts...)
}

// CreateSetupToken creates a setup token to collect buyer approval before
// saving a payment method to the vault.
// Endpoint: POST /v3/vault/setup-tokens
func (c *Client) CreateSetupToken(ctx context.Context, req vault.SetupTokenRequest, opts ...CallOption) (*vault.SetupTokenResponse, error) {
	out := &vault.SetupTokenResponse{}
	if err := c.do(ctx, "CreateSetupToken", http.MethodPost, "/v3/vault/setup-tokens", nil, nil, req, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// GetSetupToken retrieves details for a setup token by ID.
// Endpoint: GET /v3/vault/setup-tokens/{id}
func (c *Client) GetSetupToken(ctx context.Context, tokenID string, opts ...CallOption) (*vault.SetupTokenResponse, error) {
	out := &vault.SetupTokenResponse{}
	if err := c.do(ctx, "GetSetupToken", http.MethodGet, "/v3/vault/setup-tokens/{id}", []string{tokenID}, nil, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}
