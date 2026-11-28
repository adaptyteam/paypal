package paypal

import (
	"context"
	"net/http"

	"github.com/adaptyteam/paypal/v5/webprofiles"
)

// CreateWebProfile creates a web experience profile.
// Endpoint: POST /v1/payment-experience/web-profiles
func (c *Client) CreateWebProfile(ctx context.Context, req webprofiles.WebProfile, opts ...CallOption) (*webprofiles.WebProfile, error) {
	out := &webprofiles.WebProfile{}
	if err := c.do(ctx, "CreateWebProfile", http.MethodPost, "/v1/payment-experience/web-profiles", nil, nil, req, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// GetWebProfile retrieves a web experience profile by ID.
// Endpoint: GET /v1/payment-experience/web-profiles/{id}
func (c *Client) GetWebProfile(ctx context.Context, profileID string, opts ...CallOption) (*webprofiles.WebProfile, error) {
	out := &webprofiles.WebProfile{}
	if err := c.do(ctx, "GetWebProfile", http.MethodGet, "/v1/payment-experience/web-profiles/{id}", []string{profileID}, nil, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// ListWebProfiles lists all web experience profiles.
// Endpoint: GET /v1/payment-experience/web-profiles
func (c *Client) ListWebProfiles(ctx context.Context, opts ...CallOption) (webprofiles.WebProfileList, error) {
	var out webprofiles.WebProfileList
	if err := c.do(ctx, "ListWebProfiles", http.MethodGet, "/v1/payment-experience/web-profiles", nil, nil, nil, &out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateWebProfile replaces a web experience profile by ID.
// Endpoint: PUT /v1/payment-experience/web-profiles/{id}
func (c *Client) UpdateWebProfile(ctx context.Context, profileID string, req webprofiles.WebProfile, opts ...CallOption) error {
	return c.do(ctx, "UpdateWebProfile", http.MethodPut, "/v1/payment-experience/web-profiles/{id}", []string{profileID}, nil, req, nil, opts...)
}

// PatchWebProfile partially updates a web experience profile by ID.
// Endpoint: PATCH /v1/payment-experience/web-profiles/{id}
func (c *Client) PatchWebProfile(ctx context.Context, profileID string, patch webprofiles.PatchRequest, opts ...CallOption) error {
	return c.do(ctx, "PatchWebProfile", http.MethodPatch, "/v1/payment-experience/web-profiles/{id}", []string{profileID}, nil, patch, nil, opts...)
}

// DeleteWebProfile deletes a web experience profile by ID.
// Endpoint: DELETE /v1/payment-experience/web-profiles/{id}
func (c *Client) DeleteWebProfile(ctx context.Context, profileID string, opts ...CallOption) error {
	return c.do(ctx, "DeleteWebProfile", http.MethodDelete, "/v1/payment-experience/web-profiles/{id}", []string{profileID}, nil, nil, nil, opts...)
}
