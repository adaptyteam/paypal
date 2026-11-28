package paypal

import (
	"context"
	"net/http"

	"github.com/adaptyteam/paypal/v5/products"
)

// CreateProduct creates a catalog product.
// Endpoint: POST /v1/catalogs/products
func (c *Client) CreateProduct(ctx context.Context, req products.ProductRequestPOST, opts ...CallOption) (*products.Product, error) {
	out := &products.Product{}
	if err := c.do(ctx, "CreateProduct", http.MethodPost, "/v1/catalogs/products", nil, nil, req, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// GetProduct retrieves details for a catalog product by ID.
// Endpoint: GET /v1/catalogs/products/{product_id}
func (c *Client) GetProduct(ctx context.Context, productID string, opts ...CallOption) (*products.Product, error) {
	out := &products.Product{}
	if err := c.do(ctx, "GetProduct", http.MethodGet, "/v1/catalogs/products/{product_id}", []string{productID}, nil, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateProduct applies JSON Patch operations to a catalog product.
// Endpoint: PATCH /v1/catalogs/products/{product_id}
func (c *Client) UpdateProduct(ctx context.Context, productID string, patch products.PatchRequest, opts ...CallOption) error {
	return c.do(ctx, "UpdateProduct", http.MethodPatch, "/v1/catalogs/products/{product_id}", []string{productID}, nil, patch, nil, opts...)
}

// ListProducts lists catalog products.
// Endpoint: GET /v1/catalogs/products
func (c *Client) ListProducts(ctx context.Context, params *products.ProductsListParams, opts ...CallOption) (*products.ProductCollection, error) {
	out := &products.ProductCollection{}
	if err := c.do(ctx, "ListProducts", http.MethodGet, "/v1/catalogs/products", nil, params, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}
