package paypal

import (
	"context"
	"net/http"

	"github.com/adaptyteam/paypal/v5/invoicing"
)

// GenerateInvoiceNumber generates the next available invoice number for the merchant.
// Endpoint: POST /v2/invoicing/generate-next-invoice-number
func (c *Client) GenerateInvoiceNumber(ctx context.Context, req *invoicing.Fetchtype, opts ...CallOption) (*invoicing.InvoiceNumber, error) {
	out := &invoicing.InvoiceNumber{}
	if err := c.do(ctx, "GenerateInvoiceNumber", http.MethodPost, "/v2/invoicing/generate-next-invoice-number", nil, nil, req, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// CreateInvoice creates a draft invoice.
// By default it requests `Prefer: return=representation` so PayPal returns the
// full Invoice resource instead of a minimal LinkDescription. Note that
// overriding with WithPreferMinimal() causes PayPal to return a LinkDescription
// whose fields do not map onto invoicing.Invoice (yielding an empty Invoice).
// Endpoint: POST /v2/invoicing/invoices
func (c *Client) CreateInvoice(ctx context.Context, req invoicing.Invoice, opts ...CallOption) (*invoicing.Invoice, error) {
	out := &invoicing.Invoice{}
	if err := c.do(ctx, "CreateInvoice", http.MethodPost, "/v2/invoicing/invoices", nil, nil, req, out, withDefaultPreferRepresentation(opts)...); err != nil {
		return nil, err
	}
	return out, nil
}

// GetInvoice retrieves details for an invoice by ID.
// Endpoint: GET /v2/invoicing/invoices/{invoice_id}
func (c *Client) GetInvoice(ctx context.Context, invoiceID string, opts ...CallOption) (*invoicing.Invoice, error) {
	out := &invoicing.Invoice{}
	if err := c.do(ctx, "GetInvoice", http.MethodGet, "/v2/invoicing/invoices/{invoice_id}", []string{invoiceID}, nil, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// ListInvoices lists invoices.
// Endpoint: GET /v2/invoicing/invoices
func (c *Client) ListInvoices(ctx context.Context, params *invoicing.InvoicesListParams, opts ...CallOption) (*invoicing.Invoices, error) {
	out := &invoicing.Invoices{}
	if err := c.do(ctx, "ListInvoices", http.MethodGet, "/v2/invoicing/invoices", nil, params, nil, out, opts...); err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateInvoice fully updates an invoice by ID.
// By default it requests `Prefer: return=representation` so PayPal returns the
// full Invoice resource instead of a minimal LinkDescription. Note that
// overriding with WithPreferMinimal() causes PayPal to return a LinkDescription
// whose fields do not map onto invoicing.Invoice (yielding an empty Invoice).
// Endpoint: PUT /v2/invoicing/invoices/{invoice_id}
func (c *Client) UpdateInvoice(ctx context.Context, invoiceID string, req invoicing.Invoice, params *invoicing.InvoicesUpdateParams, opts ...CallOption) (*invoicing.Invoice, error) {
	out := &invoicing.Invoice{}
	if err := c.do(ctx, "UpdateInvoice", http.MethodPut, "/v2/invoicing/invoices/{invoice_id}", []string{invoiceID}, params, req, out, withDefaultPreferRepresentation(opts)...); err != nil {
		return nil, err
	}
	return out, nil
}

// DeleteInvoice deletes a draft or scheduled invoice by ID.
// Endpoint: DELETE /v2/invoicing/invoices/{invoice_id}
func (c *Client) DeleteInvoice(ctx context.Context, invoiceID string, opts ...CallOption) error {
	return c.do(ctx, "DeleteInvoice", http.MethodDelete, "/v2/invoicing/invoices/{invoice_id}", []string{invoiceID}, nil, nil, nil, opts...)
}

// SendInvoice sends an invoice to the recipient.
// Returns (nil, nil) if PayPal responds with an empty 202 Accepted body.
// Endpoint: POST /v2/invoicing/invoices/{invoice_id}/send
func (c *Client) SendInvoice(ctx context.Context, invoiceID string, req *invoicing.Notification, opts ...CallOption) (*invoicing.LinkDescription, error) {
	out := &invoicing.LinkDescription{}
	decoded, err := c.doOptional(ctx, "SendInvoice", http.MethodPost, "/v2/invoicing/invoices/{invoice_id}/send", []string{invoiceID}, nil, req, out, opts...)
	if err != nil {
		return nil, err
	}
	if !decoded {
		return nil, nil
	}
	return out, nil
}

// CancelInvoice cancels a sent invoice.
// Endpoint: POST /v2/invoicing/invoices/{invoice_id}/cancel
func (c *Client) CancelInvoice(ctx context.Context, invoiceID string, req *invoicing.Notification, opts ...CallOption) error {
	return c.do(ctx, "CancelInvoice", http.MethodPost, "/v2/invoicing/invoices/{invoice_id}/cancel", []string{invoiceID}, nil, req, nil, opts...)
}
