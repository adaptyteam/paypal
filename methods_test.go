package paypal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/adaptyteam/paypal/v5/invoicing"
	"github.com/adaptyteam/paypal/v5/orders"
	"github.com/adaptyteam/paypal/v5/payments"
	"github.com/adaptyteam/paypal/v5/payouts"
	"github.com/adaptyteam/paypal/v5/products"
	"github.com/adaptyteam/paypal/v5/subscriptions"
	"github.com/adaptyteam/paypal/v5/transactions"
	"github.com/adaptyteam/paypal/v5/vault"
	"github.com/adaptyteam/paypal/v5/webhooks"
	"github.com/adaptyteam/paypal/v5/webprofiles"
)

type recordedReq struct {
	Method string
	Path   string
	Query  string
	Header http.Header
	Body   []byte
}

func newMockClient(t *testing.T, handler func(w http.ResponseWriter, r *http.Request, body []byte)) (*Client, *recordedReq) {
	t.Helper()
	rec := &recordedReq{}
	c := handlerClient(t, func(w http.ResponseWriter, r *http.Request) {
		var body []byte
		if r.Body != nil {
			body, _ = io.ReadAll(r.Body)
		}
		rec.Method = r.Method
		rec.Path = r.URL.Path
		rec.Query = r.URL.RawQuery
		rec.Header = r.Header.Clone()
		rec.Body = body
		if handler != nil {
			handler(w, r, body)
		} else {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{}`))
		}
	})
	c.SetAccessToken("test-token")
	return c, rec
}

func assertReq(t *testing.T, rec *recordedReq, method, path string) {
	t.Helper()
	if rec.Method != method || rec.Path != path {
		t.Fatalf("got %s %s, want %s %s", rec.Method, rec.Path, method, path)
	}
	if rec.Header.Get("Authorization") != "Bearer test-token" {
		t.Fatalf("missing bearer auth header: %q", rec.Header.Get("Authorization"))
	}
}

func TestOrdersMethods(t *testing.T) {
	ctx := context.Background()

	t.Run("GetOrder", func(t *testing.T) {
		c, rec := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			_, _ = w.Write([]byte(`{"id":"ORD-1","status":"CREATED"}`))
		})
		o, err := c.GetOrder(ctx, "ORD-1", &orders.OrdersGetParams{Fields: new("payment_source")})
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodGet, "/v2/checkout/orders/ORD-1")
		if rec.Query != "fields=payment_source" || o.ID == nil || *o.ID != "ORD-1" {
			t.Fatalf("query=%q order=%+v", rec.Query, o)
		}
	})

	t.Run("CreateOrder with Vault persistency", func(t *testing.T) {
		c, rec := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			_, _ = w.Write([]byte(`{"id":"ORD-NEW","status":"PAYER_ACTION_REQUIRED"}`))
		})
		req := orders.OrderRequest{
			Intent: orders.CheckoutPaymentIntentCAPTURE,
			PurchaseUnits: []orders.PurchaseUnitRequest{
				{Amount: orders.AmountWithBreakdown{CurrencyCode: "USD", Value: "19.99"}},
			},
			PaymentSource: &orders.PaymentSource{
				Paypal: &orders.PaypalWallet{
					Attributes: &orders.PaypalWalletAttributes{
						Vault: &orders.VaultPaypalWalletBase{
							StoreInVault: new(orders.StoreInVaultInstructionONSUCCESS),
							UsageType:    orders.VaultPaypalWalletBaseUsageTypeMERCHANT,
						},
					},
					ExperienceContext: &orders.PaypalWalletExperienceContext{
						ReturnURL: new("https://example.com/ok"),
						CancelURL: new("https://example.com/cancel"),
					},
				},
			},
		}
		o, err := c.CreateOrder(ctx, req, WithRequestID("req-1"))
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v2/checkout/orders")
		if rec.Header.Get("PayPal-Request-Id") != "req-1" {
			t.Fatalf("missing request ID header")
		}
		if !strings.Contains(string(rec.Body), `"store_in_vault":"ON_SUCCESS"`) || !strings.Contains(string(rec.Body), `"usage_type":"MERCHANT"`) {
			t.Fatalf("unexpected request body: %s", string(rec.Body))
		}
		if o.ID == nil || *o.ID != "ORD-NEW" {
			t.Fatalf("unexpected order: %+v", o)
		}
	})

	t.Run("UpdateOrder", func(t *testing.T) {
		c, rec := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			w.WriteHeader(http.StatusNoContent)
		})
		err := c.UpdateOrder(ctx, "ORD-1", orders.PatchRequest{
			{Op: orders.PatchOpReplace, Path: new("/intent"), Value: "CAPTURE"},
		})
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPatch, "/v2/checkout/orders/ORD-1")
	})

	t.Run("ConfirmOrderPaymentSource", func(t *testing.T) {
		c, rec := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			_, _ = w.Write([]byte(`{"id":"ORD-1","status":"APPROVED"}`))
		})
		o, err := c.ConfirmOrderPaymentSource(ctx, "ORD-1", orders.ConfirmOrderRequest{
			PaymentSource: orders.PaymentSource{Paypal: &orders.PaypalWallet{VaultID: new("VT-1")}},
		})
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v2/checkout/orders/ORD-1/confirm-payment-source")
		if o.Status == nil || *o.Status != orders.OrderStatusAPPROVED {
			t.Fatalf("unexpected status: %+v", o.Status)
		}
	})

	t.Run("AuthorizeOrder", func(t *testing.T) {
		c, rec := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			_, _ = w.Write([]byte(`{"id":"ORD-1","status":"COMPLETED"}`))
		})
		resp, err := c.AuthorizeOrder(ctx, "ORD-1", nil)
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v2/checkout/orders/ORD-1/authorize")
		if len(rec.Body) != 0 || resp.ID == nil || *resp.ID != "ORD-1" {
			t.Fatalf("body=%q resp=%+v", string(rec.Body), resp)
		}
	})

	t.Run("CaptureOrder", func(t *testing.T) {
		c, rec := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			_, _ = w.Write([]byte(`{"id":"ORD-1","status":"COMPLETED"}`))
		})
		resp, err := c.CaptureOrder(ctx, "ORD-1", nil, WithRequestID("cap-1"))
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v2/checkout/orders/ORD-1/capture")
		if rec.Header.Get("Prefer") != "return=representation" || rec.Header.Get("PayPal-Request-Id") != "cap-1" {
			t.Fatalf("unexpected headers: %+v", rec.Header)
		}
		if resp.ID == nil || *resp.ID != "ORD-1" {
			t.Fatalf("unexpected resp: %+v", resp)
		}
	})

	t.Run("AddOrderTracking and UpdateOrderTracking", func(t *testing.T) {
		c, rec := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			_, _ = w.Write([]byte(`{"id":"ORD-1"}`))
		})
		_, err := c.AddOrderTracking(ctx, "ORD-1", orders.OrderTrackerRequest{CaptureID: "CAP-1", TrackingNumber: "1Z999"})
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v2/checkout/orders/ORD-1/track")

		c2, rec2 := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			w.WriteHeader(http.StatusNoContent)
		})
		err = c2.UpdateOrderTracking(ctx, "ORD-1", "TRK-1", orders.PatchRequest{{Op: orders.PatchOpReplace, Path: new("/status"), Value: "CANCELLED"}})
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec2, http.MethodPatch, "/v2/checkout/orders/ORD-1/trackers/TRK-1")
	})
}

func TestPaymentsMethods(t *testing.T) {
	ctx := context.Background()

	t.Run("GetAuthorization", func(t *testing.T) {
		c, rec := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			_, _ = w.Write([]byte(`{"id":"AUTH-1","status":"CREATED"}`))
		})
		auth, err := c.GetAuthorization(ctx, "AUTH-1")
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodGet, "/v2/payments/authorizations/AUTH-1")
		if auth.ID == nil || *auth.ID != "AUTH-1" {
			t.Fatalf("unexpected auth: %+v", auth)
		}
	})

	t.Run("CaptureAuthorization", func(t *testing.T) {
		c, rec := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			_, _ = w.Write([]byte(`{"id":"CAP-1","status":"COMPLETED"}`))
		})
		capResp, err := c.CaptureAuthorization(ctx, "AUTH-1", &payments.CaptureRequest{
			Amount:       &payments.Money{CurrencyCode: "USD", Value: "10.00"},
			FinalCapture: new(false),
		}, WithRequestID("auth-cap-1"))
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v2/payments/authorizations/AUTH-1/capture")
		if !strings.Contains(string(rec.Body), `"final_capture":false`) {
			t.Fatalf("expected explicit final_capture:false in body: %s", string(rec.Body))
		}
		if capResp.ID == nil || *capResp.ID != "CAP-1" {
			t.Fatalf("unexpected cap: %+v", capResp)
		}
	})

	t.Run("VoidAuthorization 200", func(t *testing.T) {
		c, rec := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			_, _ = w.Write([]byte(`{"id":"AUTH-1","status":"VOIDED"}`))
		})
		auth, err := c.VoidAuthorization(ctx, "AUTH-1", WithPreferRepresentation())
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v2/payments/authorizations/AUTH-1/void")
		if auth.ID == nil || *auth.ID != "AUTH-1" {
			t.Fatalf("unexpected auth: %+v", auth)
		}
	})

	t.Run("ReauthorizeAuthorization", func(t *testing.T) {
		c, rec := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			_, _ = w.Write([]byte(`{"id":"AUTH-2"}`))
		})
		auth, err := c.ReauthorizeAuthorization(ctx, "AUTH-1", &payments.ReauthorizeRequest{
			Amount: &payments.Money{CurrencyCode: "EUR", Value: "25.00"},
		})
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v2/payments/authorizations/AUTH-1/reauthorize")
		if !strings.Contains(string(rec.Body), `"currency_code":"EUR"`) || auth.ID == nil || *auth.ID != "AUTH-2" {
			t.Fatalf("body=%s auth=%+v", string(rec.Body), auth)
		}
	})

	t.Run("GetCapture, RefundCapture, GetRefund", func(t *testing.T) {
		c, rec := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			_, _ = w.Write([]byte(`{"id":"CAP-1"}`))
		})
		if _, err := c.GetCapture(ctx, "CAP-1"); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodGet, "/v2/payments/captures/CAP-1")

		c2, rec2 := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			_, _ = w.Write([]byte(`{"id":"REF-1"}`))
		})
		if _, err := c2.RefundCapture(ctx, "CAP-1", &payments.RefundRequest{
			Amount:      &payments.Money{CurrencyCode: "USD", Value: "5.00"},
			NoteToPayer: new("Partial"),
		}, WithRequestID("ref-1")); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec2, http.MethodPost, "/v2/payments/captures/CAP-1/refund")

		// Verify fixed plural /v2/payments/refunds/{id} URL!
		c3, rec3 := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			_, _ = w.Write([]byte(`{"id":"REF-1","status":"COMPLETED"}`))
		})
		ref, err := c3.GetRefund(ctx, "REF-1")
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec3, http.MethodGet, "/v2/payments/refunds/REF-1")
		if ref.ID == nil || *ref.ID != "REF-1" {
			t.Fatalf("unexpected refund: %+v", ref)
		}
	})
}

func TestSubscriptionsAndPlansMethods(t *testing.T) {
	ctx := context.Background()

	// Plans
	{
		c, rec := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			_, _ = w.Write([]byte(`{"id":"P-1"}`))
		})
		p, err := c.CreateSubscriptionPlan(ctx, subscriptions.PlanRequestPOST{
			ProductID: "PROD-1",
			Name:      "Pro",
			Status:    new(subscriptions.PlanRequestPOSTStatusACTIVE),
			BillingCycles: subscriptions.BillingCycleList{
				{
					Frequency:   subscriptions.Frequency{IntervalUnit: subscriptions.FrequencyIntervalUnitMONTH, IntervalCount: new(1)},
					TenureType:  subscriptions.BillingCycleTenureTypeREGULAR,
					Sequence:    1,
					TotalCycles: new(0),
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v1/billing/plans")
		if !strings.Contains(string(rec.Body), `"total_cycles":0`) || p.ID == nil || *p.ID != "P-1" {
			t.Fatalf("body=%s plan=%+v", string(rec.Body), p)
		}
	}
	{
		c, rec := newMockClient(t, nil)
		if _, err := c.GetSubscriptionPlan(ctx, "P-1"); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodGet, "/v1/billing/plans/P-1")
	}
	{
		c, rec := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) { w.WriteHeader(http.StatusNoContent) })
		if err := c.UpdateSubscriptionPlan(ctx, "P-1", subscriptions.PatchRequest{{Op: subscriptions.PatchOpReplace, Path: new("/description"), Value: "New"}}); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPatch, "/v1/billing/plans/P-1")
	}
	{
		c, rec := newMockClient(t, nil)
		if _, err := c.ListSubscriptionPlans(ctx, &subscriptions.PlansListParams{ProductID: new("PROD-1"), PageSize: new(10)}); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodGet, "/v1/billing/plans")
		if !strings.Contains(rec.Query, "product_id=PROD-1") || !strings.Contains(rec.Query, "page_size=10") {
			t.Fatalf("unexpected query: %q", rec.Query)
		}
	}
	{
		c, rec := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) { w.WriteHeader(http.StatusNoContent) })
		if err := c.ActivateSubscriptionPlan(ctx, "P-1"); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v1/billing/plans/P-1/activate")
		if err := c.DeactivateSubscriptionPlan(ctx, "P-1"); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v1/billing/plans/P-1/deactivate")
		if err := c.UpdateSubscriptionPlanPricing(ctx, "P-1", subscriptions.UpdatePricingSchemesListRequest{
			PricingSchemes: subscriptions.UpdatePricingSchemeRequestList{{BillingCycleSequence: 1}},
		}); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v1/billing/plans/P-1/update-pricing-schemes")
	}

	// Subscriptions
	{
		c, rec := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			_, _ = w.Write([]byte(`{"id":"I-1","status":"APPROVAL_PENDING"}`))
		})
		sub, err := c.CreateSubscription(ctx, subscriptions.SubscriptionRequestPost{
			PlanID: "P-1",
			ApplicationContext: &subscriptions.ApplicationContext{
				BrandName: new("Adapty"),
				ReturnURL: new("https://example.com/ok"),
				CancelURL: new("https://example.com/cancel"),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v1/billing/subscriptions")
		if rec.Header.Get("Prefer") != "return=representation" || !strings.Contains(string(rec.Body), `"return_url":"https://example.com/ok"`) || sub.ID == nil || *sub.ID != "I-1" {
			t.Fatalf("headers=%v body=%s sub=%+v", rec.Header, string(rec.Body), sub)
		}

		// Omitting ReturnURL/CancelURL (e.g. PayPal JS button setting only UserAction)
		// must omit both keys from JSON instead of sending "" (which PayPal rejects with 400).
		_, err = c.CreateSubscription(ctx, subscriptions.SubscriptionRequestPost{
			PlanID: "P-1",
			ApplicationContext: &subscriptions.ApplicationContext{
				UserAction: new(subscriptions.ApplicationContextUserActionSUBSCRIBENOW),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(rec.Body), `"return_url"`) || strings.Contains(string(rec.Body), `"cancel_url"`) || !strings.Contains(string(rec.Body), `"user_action":"SUBSCRIBE_NOW"`) {
			t.Fatalf("expected return_url/cancel_url omitted when nil, got body: %s", string(rec.Body))
		}
	}
	{
		c, rec := newMockClient(t, nil)
		if _, err := c.GetSubscription(ctx, "I-1", &subscriptions.SubscriptionsGetParams{Fields: new("plan")}); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodGet, "/v1/billing/subscriptions/I-1")
		if rec.Query != "fields=plan" {
			t.Fatalf("unexpected query: %q", rec.Query)
		}
	}
	{
		c, rec := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) { w.WriteHeader(http.StatusNoContent) })
		if err := c.UpdateSubscription(ctx, "I-1", subscriptions.PatchRequest{{Op: subscriptions.PatchOpReplace, Path: new("/custom_id"), Value: "C1"}}); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPatch, "/v1/billing/subscriptions/I-1")
		if err := c.ActivateSubscription(ctx, "I-1", &subscriptions.SubscriptionActivateRequest{Reason: new("resume")}); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v1/billing/subscriptions/I-1/activate")
		if err := c.CancelSubscription(ctx, "I-1", subscriptions.SubscriptionCancelRequest{Reason: "bye"}); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v1/billing/subscriptions/I-1/cancel")
		if err := c.SuspendSubscription(ctx, "I-1", subscriptions.SubscriptionSuspendRequest{Reason: "pause"}); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v1/billing/subscriptions/I-1/suspend")
	}
	{
		c, rec := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			_, _ = w.Write([]byte(`{"id":"TX-1","status":"COMPLETED","time":"2024-03-15T10:00:00Z","amount_with_breakdown":{"gross_amount":{"currency_code":"USD","value":"9.99"}}}`))
		})
		tx, err := c.CaptureSubscription(ctx, "I-1", subscriptions.SubscriptionCaptureRequest{
			Amount:      subscriptions.Money{CurrencyCode: "USD", Value: "9.99"},
			CaptureType: subscriptions.SubscriptionCaptureRequestCaptureTypeOUTSTANDINGBALANCE,
			Note:        "Balance",
		})
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v1/billing/subscriptions/I-1/capture")
		if tx.AmountWithBreakdown.GrossAmount.Value != "9.99" {
			t.Fatalf("unexpected tx: %+v", tx)
		}
	}
	{
		c, rec := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			_, _ = w.Write([]byte(`{"plan_id":"P-2","plan_overridden":true}`))
		})
		rev, err := c.ReviseSubscription(ctx, "I-1", subscriptions.SubscriptionReviseRequest{
			PlanID: new("P-2"),
			ApplicationContext: &subscriptions.SubscriptionReviseRequest_ApplicationContext{
				BrandName: new("Adapty"),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v1/billing/subscriptions/I-1/revise")
		if strings.Contains(string(rec.Body), `"return_url"`) || strings.Contains(string(rec.Body), `"cancel_url"`) {
			t.Fatalf("revise application_context must omit nil return_url/cancel_url, got: %s", string(rec.Body))
		}
		if rev.PlanID == nil || *rev.PlanID != "P-2" {
			t.Fatalf("unexpected revise resp: %+v", rev)
		}
	}
	{
		c, rec := newMockClient(t, nil)
		if _, err := c.ListSubscriptionTransactions(ctx, "I-1", subscriptions.SubscriptionsTransactionsParams{
			StartTime: "2024-01-01T00:00:00Z",
			EndTime:   "2024-02-01T00:00:00Z",
		}); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodGet, "/v1/billing/subscriptions/I-1/transactions")
		if !strings.Contains(rec.Query, "start_time=2024-01-01T00%3A00%3A00Z") || !strings.Contains(rec.Query, "end_time=2024-02-01T00%3A00%3A00Z") {
			t.Fatalf("unexpected query: %q", rec.Query)
		}
	}
}

func TestProductsInvoicingPayoutsWebprofilesTransactionsVaultIdentity(t *testing.T) {
	ctx := context.Background()

	// Products
	{
		c, rec := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			_, _ = w.Write([]byte(`{"id":"PROD-1","name":"App"}`))
		})
		p, err := c.CreateProduct(ctx, products.ProductRequestPOST{Name: "App", Type: products.ProductRequestPOSTTypeSERVICE})
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v1/catalogs/products")
		if p.ID == nil || *p.ID != "PROD-1" {
			t.Fatalf("unexpected product: %+v", p)
		}
		if _, err := c.GetProduct(ctx, "PROD-1"); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodGet, "/v1/catalogs/products/PROD-1")
		if err := c.UpdateProduct(ctx, "PROD-1", products.PatchRequest{{Op: products.PatchOpRemove, Path: new("/description")}}); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPatch, "/v1/catalogs/products/PROD-1")
		if strings.Contains(string(rec.Body), `"value"`) {
			t.Fatalf("remove patch must omit value field, got: %s", string(rec.Body))
		}
		if _, err := c.ListProducts(ctx, &products.ProductsListParams{Page: new(1), PageSize: new(25)}); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodGet, "/v1/catalogs/products")
	}

	// Invoicing
	{
		c, rec := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			_, _ = w.Write([]byte(`{"invoice_number":"0001"}`))
		})
		num, err := c.GenerateInvoiceNumber(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v2/invoicing/generate-next-invoice-number")
		if num.InvoiceNumber == nil || *num.InvoiceNumber != "0001" {
			t.Fatalf("unexpected invoice number: %+v", num)
		}
		if _, err := c.CreateInvoice(ctx, invoicing.Invoice{Detail: invoicing.InvoiceDetail{CurrencyCode: "USD"}}); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v2/invoicing/invoices")
		if rec.Header.Get("Prefer") != "return=representation" {
			t.Fatalf("CreateInvoice expected Prefer: return=representation, got %q", rec.Header.Get("Prefer"))
		}
		if _, err := c.GetInvoice(ctx, "INV-1"); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodGet, "/v2/invoicing/invoices/INV-1")
		if _, err := c.ListInvoices(ctx, &invoicing.InvoicesListParams{Page: new(1)}); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodGet, "/v2/invoicing/invoices")
		if _, err := c.UpdateInvoice(ctx, "INV-1", invoicing.Invoice{Detail: invoicing.InvoiceDetail{CurrencyCode: "USD"}}, &invoicing.InvoicesUpdateParams{SendToRecipient: new(true)}); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPut, "/v2/invoicing/invoices/INV-1")
		if rec.Query != "send_to_recipient=true" || rec.Header.Get("Prefer") != "return=representation" {
			t.Fatalf("unexpected update query=%q prefer=%q", rec.Query, rec.Header.Get("Prefer"))
		}
		if _, err := c.UpdateInvoice(ctx, "INV-1", invoicing.Invoice{Detail: invoicing.InvoiceDetail{CurrencyCode: "USD"}}, nil, WithPreferMinimal()); err != nil {
			t.Fatal(err)
		}
		if rec.Header.Get("Prefer") != "return=minimal" {
			t.Fatalf("UpdateInvoice expected WithPreferMinimal override, got %q", rec.Header.Get("Prefer"))
		}
		if err := c.DeleteInvoice(ctx, "INV-1"); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodDelete, "/v2/invoicing/invoices/INV-1")
		if _, err := c.SendInvoice(ctx, "INV-1", &invoicing.Notification{Subject: new("Invoice")}); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v2/invoicing/invoices/INV-1/send")
		c202, _ := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
			w.WriteHeader(http.StatusAccepted)
		})
		link202, err := c202.SendInvoice(ctx, "INV-1", nil)
		if err != nil || link202 != nil {
			t.Fatalf("SendInvoice on empty 202 expected (nil, nil), got link=%+v err=%v", link202, err)
		}
		if err := c.CancelInvoice(ctx, "INV-1", nil); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v2/invoicing/invoices/INV-1/cancel")
	}

	// Payouts
	{
		c, rec := newMockClient(t, nil)
		if _, err := c.CreatePayout(ctx, payouts.CreatePayoutRequest{
			SenderBatchHeader: payouts.SenderBatchHeader{EmailSubject: new("Payout")},
			Items: payouts.PayoutItemRequestList{
				{Receiver: "user@example.com", Amount: payouts.Currency{Currency: "USD", Value: "10.00"}},
			},
		}); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v1/payments/payouts")
		if _, err := c.GetPayout(ctx, "BATCH-1", &payouts.PayoutsGetParams{Page: new(1)}); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodGet, "/v1/payments/payouts/BATCH-1")
		if _, err := c.GetPayoutItem(ctx, "ITEM-1"); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodGet, "/v1/payments/payouts-item/ITEM-1")
		if _, err := c.CancelPayoutItem(ctx, "ITEM-1"); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v1/payments/payouts-item/ITEM-1/cancel")
	}

	// Web Profiles
	{
		c, rec := newMockClient(t, func(w http.ResponseWriter, r *http.Request, _ []byte) {
			if r.Method == http.MethodGet && r.URL.Path == "/v1/payment-experience/web-profiles" {
				_, _ = w.Write([]byte(`[{"id":"XP-1","name":"Shop"}]`))
				return
			}
			_, _ = w.Write([]byte(`{"id":"XP-1","name":"Shop"}`))
		})
		if _, err := c.CreateWebProfile(ctx, webprofiles.WebProfile{Name: "Shop"}); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v1/payment-experience/web-profiles")
		if _, err := c.GetWebProfile(ctx, "XP-1"); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodGet, "/v1/payment-experience/web-profiles/XP-1")
		list, err := c.ListWebProfiles(ctx)
		if err != nil || len(list) != 1 {
			t.Fatalf("ListWebProfiles err=%v list=%+v", err, list)
		}
		assertReq(t, rec, http.MethodGet, "/v1/payment-experience/web-profiles")
		if err := c.UpdateWebProfile(ctx, "", webprofiles.WebProfile{Name: "Shop"}); err == nil {
			t.Fatal("expected error for empty profileID")
		}
		if err := c.UpdateWebProfile(ctx, "XP-1", webprofiles.WebProfile{Name: "Shop2"}); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPut, "/v1/payment-experience/web-profiles/XP-1")
		if err := c.PatchWebProfile(ctx, "XP-1", webprofiles.PatchRequest{{Op: webprofiles.PatchOpRemove, Path: new("/flow_config/landing_page_type")}}); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPatch, "/v1/payment-experience/web-profiles/XP-1")
		if strings.Contains(string(rec.Body), `"value"`) {
			t.Fatalf("webprofile remove patch must omit value field, got: %s", string(rec.Body))
		}
		if err := c.DeleteWebProfile(ctx, "XP-1"); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodDelete, "/v1/payment-experience/web-profiles/XP-1")
	}

	// Transactions
	{
		c, rec := newMockClient(t, nil)
		if _, err := c.ListTransactions(ctx, transactions.SearchGetParams{
			StartDate:     "2024-01-01T00:00:00Z",
			EndDate:       "2024-01-31T23:59:59Z",
			TransactionID: new("TX-99"),
			PageSize:      new(50),
		}); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodGet, "/v1/reporting/transactions")
		if !strings.Contains(rec.Query, "transaction_id=TX-99") || !strings.Contains(rec.Query, "page_size=50") {
			t.Fatalf("unexpected query: %q", rec.Query)
		}
		if _, err := c.ListBalances(ctx, &transactions.BalancesGetParams{CurrencyCode: new("USD")}); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodGet, "/v1/reporting/balances")
		if rec.Query != "currency_code=USD" {
			t.Fatalf("unexpected query: %q", rec.Query)
		}
	}

	// Vault v3 (realistic PayPal Wallet setup-token -> payment-token exchange)
	{
		c, rec := newMockClient(t, func(w http.ResponseWriter, r *http.Request, _ []byte) {
			switch r.URL.Path {
			case "/v3/vault/setup-tokens":
				_, _ = w.Write([]byte(`{"id":"SETUP-1","status":"PAYER_ACTION_REQUIRED","customer":{"id":"CUST-1"}}`))
			case "/v3/vault/payment-tokens":
				if r.Method == http.MethodGet {
					_, _ = w.Write([]byte(`{"customer":{"id":"CUST-1"},"total_items":1,"payment_tokens":[{"id":"TOK-1"}]}`))
					return
				}
				_, _ = w.Write([]byte(`{"id":"TOK-1","customer":{"id":"CUST-1"}}`))
			default:
				_, _ = w.Write([]byte(`{"id":"TOK-1","customer":{"id":"CUST-1"}}`))
			}
		})

		setupResp, err := c.CreateSetupToken(ctx, vault.SetupTokenRequest{
			Customer: &vault.SetupTokenRequest_Customer{
				MerchantCustomerID: new("user-42"),
			},
			PaymentSource: vault.SetupTokenRequest_PaymentSource{
				Paypal: &vault.PaypalWalletRequest{
					Description:  new("Adapty recurring billing"),
					UsageType:    new(vault.PaypalWalletRequestUsageTypeMERCHANT),
					UsagePattern: new(vault.PaypalWalletRequestUsagePatternIMMEDIATE),
					ExperienceContext: &vault.ExperienceContext{
						BrandName: new("Adapty"),
						ReturnURL: new("https://example.com/vault/return"),
						CancelURL: new("https://example.com/vault/cancel"),
					},
				},
			},
		}, WithRequestID("setup-req-1"))
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v3/vault/setup-tokens")
		if rec.Header.Get("PayPal-Request-Id") != "setup-req-1" ||
			!strings.Contains(string(rec.Body), `"usage_type":"MERCHANT"`) ||
			!strings.Contains(string(rec.Body), `"merchant_customer_id":"user-42"`) ||
			setupResp.ID == nil || *setupResp.ID != "SETUP-1" {
			t.Fatalf("unexpected setup token result: body=%s resp=%+v", string(rec.Body), setupResp)
		}

		if _, err := c.GetSetupToken(ctx, "SETUP-1"); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodGet, "/v3/vault/setup-tokens/SETUP-1")

		payTok, err := c.CreatePaymentToken(ctx, vault.PaymentTokenRequest{
			Customer: &vault.PaymentTokenRequest_Customer{
				ID: new("CUST-1"),
			},
			PaymentSource: vault.DefinitionsPaymentSource{
				Token: &vault.TokenIDRequest{
					ID:   "SETUP-1",
					Type: vault.TokenIDRequestTypeSETUPTOKEN,
				},
			},
		}, WithRequestID("tok-req-1"))
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodPost, "/v3/vault/payment-tokens")
		if !strings.Contains(string(rec.Body), `"type":"SETUP_TOKEN"`) || payTok.ID == nil || *payTok.ID != "TOK-1" {
			t.Fatalf("unexpected payment token result: body=%s resp=%+v", string(rec.Body), payTok)
		}

		if _, err := c.GetPaymentToken(ctx, "TOK-1"); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodGet, "/v3/vault/payment-tokens/TOK-1")

		toks, err := c.ListPaymentTokens(ctx, vault.CustomerPaymentTokensGetParams{CustomerID: "CUST-1", PageSize: new(10)})
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodGet, "/v3/vault/payment-tokens")
		if !strings.Contains(rec.Query, "customer_id=CUST-1") || len(toks.PaymentTokens) != 1 {
			t.Fatalf("unexpected list tokens: query=%q resp=%+v", rec.Query, toks)
		}

		if err := c.DeletePaymentToken(ctx, "TOK-1"); err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodDelete, "/v3/vault/payment-tokens/TOK-1")
	}

	// Identity (both quoted-string and native JSON booleans)
	{
		c, rec := newMockClient(t, func(w http.ResponseWriter, r *http.Request, _ []byte) {
			if r.URL.Query().Get("schema") == "openid" {
				_, _ = w.Write([]byte(`{"user_id":"u2","name":"Jane","email":"j@example.com","verified":true,"verified_account":false}`))
				return
			}
			_, _ = w.Write([]byte(`{"user_id":"https://www.paypal.com/webapps/auth/server/1","name":"Peter Pepper","email":"pp@example.com","verified":"true","verified_account":"true"}`))
		})
		u, err := c.GetUserInfo(ctx, "paypalv1.1")
		if err != nil {
			t.Fatal(err)
		}
		assertReq(t, rec, http.MethodGet, "/v1/identity/openidconnect/userinfo")
		if rec.Query != "schema=paypalv1.1" || u.Email != "pp@example.com" || !u.Verified || !u.VerifiedAccount {
			t.Fatalf("query=%q user=%+v", rec.Query, u)
		}
		u2, err := c.GetUserInfo(ctx, "openid")
		if err != nil || !u2.Verified || u2.VerifiedAccount {
			t.Fatalf("openid bool decode failed: err=%v user=%+v", err, u2)
		}
	}
}

func TestEmptyPathIDsFailFastWithoutNetwork(t *testing.T) {
	ctx := context.Background()
	called := false
	c := handlerClient(t, func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})
	c.SetAccessToken("tok")

	checks := []error{
		func() error { _, err := c.GetOrder(ctx, "", nil); return err }(),
		func() error { _, err := c.GetOrder(ctx, "..", nil); return err }(),
		func() error { _, err := c.GetOrder(ctx, ".", nil); return err }(),
		func() error { _, err := c.GetOrder(ctx, "   ", nil); return err }(),
		c.UpdateOrder(ctx, "", nil),
		c.UpdateOrderTracking(ctx, "ORD-1", "..", nil),
		func() error { _, err := c.GetAuthorization(ctx, ""); return err }(),
		func() error { _, err := c.GetCapture(ctx, ""); return err }(),
		func() error { _, err := c.GetRefund(ctx, ""); return err }(),
		func() error { _, err := c.GetSubscriptionPlan(ctx, ""); return err }(),
		func() error { _, err := c.GetSubscription(ctx, "", nil); return err }(),
		func() error { _, err := c.GetProduct(ctx, ""); return err }(),
		func() error { _, err := c.GetInvoice(ctx, ""); return err }(),
		func() error { _, err := c.GetPayout(ctx, "", nil); return err }(),
		func() error { _, err := c.GetWebhook(ctx, ".."); return err }(),
		func() error { _, err := c.GetWebhookEvent(ctx, ""); return err }(),
		func() error { _, err := c.GetPaymentToken(ctx, ""); return err }(),
		func() error { _, err := c.GetSetupToken(ctx, ""); return err }(),
	}
	for i, err := range checks {
		if err == nil {
			t.Fatalf("check %d: expected error for empty path ID", i)
		}
	}
	if called {
		t.Fatal("expected zero HTTP requests when path IDs are empty")
	}
}

func TestWebhooksMethodsAndRawSignatureVerification(t *testing.T) {
	ctx := context.Background()

	c, rec := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		_, _ = w.Write([]byte(`{"verification_status":"SUCCESS"}`))
	})

	// Deliberately preserve key order, whitespace, extra unknown top-level field,
	// and colonless +0000 transmission time header to verify zero mutation.
	rawEvent := `{"z_extra_field":123,  "id":"WH-1","event_type":"PAYMENT.CAPTURE.COMPLETED","resource":{"b":2,"a":1}}`
	incoming := httptest.NewRequest(http.MethodPost, "https://merchant.example.com/webhook", strings.NewReader(rawEvent))
	incoming.Header.Set("PAYPAL-AUTH-ALGO", "SHA256withRSA")
	incoming.Header.Set("PAYPAL-CERT-URL", "https://api.paypal.com/cert.pem")
	incoming.Header.Set("PAYPAL-TRANSMISSION-ID", "trans-1")
	incoming.Header.Set("PAYPAL-TRANSMISSION-SIG", "sig-base64")
	incoming.Header.Set("PAYPAL-TRANSMISSION-TIME", "2024-03-15T10:00:00+0000")

	resp, err := c.VerifyWebhookSignature(ctx, incoming, "WH-ID-1")
	if err != nil {
		t.Fatal(err)
	}
	assertReq(t, rec, http.MethodPost, "/v1/notifications/verify-webhook-signature")
	if resp.VerificationStatus != webhooks.VerifyWebhookSignatureResponseVerificationStatusSUCCESS {
		t.Fatalf("unexpected verification status: %q", resp.VerificationStatus)
	}

	// Incoming request body must be restored so callers can still read it.
	restored, err := io.ReadAll(incoming.Body)
	if err != nil || string(restored) != rawEvent {
		t.Fatalf("incoming body not restored: got %q", string(restored))
	}

	// Outgoing webhook_event must preserve raw JSON fields/order verbatim and
	// preserve the colonless +0000 transmission_time string.
	var sent struct {
		TransmissionTime string          `json:"transmission_time"`
		WebhookID        string          `json:"webhook_id"`
		WebhookEvent     json.RawMessage `json:"webhook_event"`
	}
	if err := json.Unmarshal(rec.Body, &sent); err != nil {
		t.Fatal(err)
	}
	if sent.TransmissionTime != "2024-03-15T10:00:00+0000" || sent.WebhookID != "WH-ID-1" {
		t.Fatalf("unexpected verification headers sent: %+v", sent)
	}
	var compactWant bytes.Buffer
	_ = json.Compact(&compactWant, []byte(rawEvent))
	if string(sent.WebhookEvent) != compactWant.String() {
		t.Fatalf("webhook_event mutated!\ngot:  %s\nwant: %s", string(sent.WebhookEvent), compactWant.String())
	}

	// VerifyWebhook one-shot helper: SUCCESS returns parsed *RawWebhookEvent,
	// FAILURE returns ErrWebhookSignatureInvalid.
	parsedEv, err := c.VerifyWebhook(ctx, []byte(rawEvent), incoming.Header, "WH-ID-1")
	if err != nil {
		t.Fatalf("VerifyWebhook(SUCCESS) failed: %v", err)
	}
	if parsedEv.ID != "WH-1" || parsedEv.EventType != EventPaymentCaptureCompleted {
		t.Fatalf("unexpected VerifyWebhook parsed event: %+v", parsedEv)
	}
	cFail, _ := newMockClient(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		_, _ = w.Write([]byte(`{"verification_status":"FAILURE"}`))
	})
	if _, err := cFail.VerifyWebhook(ctx, []byte(rawEvent), incoming.Header, "WH-ID-1"); !errors.Is(err, ErrWebhookSignatureInvalid) {
		t.Fatalf("expected ErrWebhookSignatureInvalid on FAILURE, got %v", err)
	}
	if (*webhooks.VerifyWebhookSignatureResponse)(nil).IsSuccess() {
		t.Fatal("nil VerifyWebhookSignatureResponse.IsSuccess() must be false")
	}
	if !resp.IsSuccess() {
		t.Fatal("SUCCESS VerifyWebhookSignatureResponse.IsSuccess() must be true")
	}

	// Order.VaultID() sibling helper across payment sources and nil cases
	if (*orders.Order)(nil).VaultID() != "" || (&orders.Order{}).VaultID() != "" {
		t.Fatal("empty/nil Order.VaultID() should be empty")
	}
	for _, tc := range []struct {
		name string
		ord  orders.Order
		want string
	}{
		{"card", orders.Order{PaymentSource: &orders.PaymentSourceResponse{Card: &orders.CardResponse{Attributes: &orders.CardAttributesResponse{Vault: &orders.CardVaultResponse{ID: new("VT-CARD")}}}}}, "VT-CARD"},
		{"venmo", orders.Order{PaymentSource: &orders.PaymentSourceResponse{Venmo: &orders.VenmoWalletResponse{Attributes: &orders.VenmoWalletAttributesResponse{Vault: &orders.VenmoVaultResponse{ID: new("VT-VENMO")}}}}}, "VT-VENMO"},
		{"apple_pay_attr", orders.Order{PaymentSource: &orders.PaymentSourceResponse{ApplePay: &orders.ApplePay{Attributes: &orders.ApplePayAttributesResponse{Vault: &orders.VaultResponse{ID: new("VT-AP")}}}}}, "VT-AP"},
		{"apple_pay_card", orders.Order{PaymentSource: &orders.PaymentSourceResponse{ApplePay: &orders.ApplePay{Card: &orders.ApplePayCardResponse{Attributes: &orders.CardAttributesResponse{Vault: &orders.CardVaultResponse{ID: new("VT-APC")}}}}}}, "VT-APC"},
	} {
		if got := tc.ord.VaultID(); got != tc.want {
			t.Fatalf("%s: VaultID() = %q, want %q", tc.name, got, tc.want)
		}
	}

	// Fail-fast on missing signature header or oversized webhook body
	badReq := httptest.NewRequest(http.MethodPost, "https://merchant.example.com/webhook", strings.NewReader(`{"id":"1"}`))
	if _, err := c.VerifyWebhookSignature(ctx, badReq, "WH-ID-1"); err == nil {
		t.Fatal("expected error when PayPal signature headers are missing")
	}
	hugeReq := httptest.NewRequest(http.MethodPost, "https://merchant.example.com/webhook", bytes.NewReader(bytes.Repeat([]byte("a"), maxWebhookBodyBytes+1)))
	if _, err := c.VerifyWebhookSignature(ctx, hugeReq, "WH-ID-1"); err == nil {
		t.Fatal("expected error for oversized webhook body")
	}

	// CRUD + list + event methods (verifying clean Webhooks/Events/EventTypes slice fields)
	c2, rec2 := newMockClient(t, func(w http.ResponseWriter, r *http.Request, _ []byte) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/notifications/webhooks":
			_, _ = w.Write([]byte(`{"webhooks":[{"id":"WH-1","url":"https://example.com/wh"}]}`))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/event-types"):
			_, _ = w.Write([]byte(`{"event_types":[{"name":"PAYMENT.CAPTURE.COMPLETED"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/notifications/webhooks-events":
			_, _ = w.Write([]byte(`{"count":1,"events":[{"id":"EV-1","event_type":"PAYMENT.CAPTURE.COMPLETED"}]}`))
		default:
			_, _ = w.Write([]byte(`{"id":"EV-1","event_type":"PAYMENT.CAPTURE.COMPLETED"}`))
		}
	})
	if _, err := c2.CreateWebhook(ctx, webhooks.Webhook{URL: "https://example.com/wh"}); err != nil {
		t.Fatal(err)
	}
	assertReq(t, rec2, http.MethodPost, "/v1/notifications/webhooks")
	if _, err := c2.GetWebhook(ctx, "WH-1"); err != nil {
		t.Fatal(err)
	}
	assertReq(t, rec2, http.MethodGet, "/v1/notifications/webhooks/WH-1")
	if _, err := c2.UpdateWebhook(ctx, "WH-1", webhooks.PatchRequest{{Op: webhooks.PatchOpRemove, Path: new("/url")}}); err != nil {
		t.Fatal(err)
	}
	assertReq(t, rec2, http.MethodPatch, "/v1/notifications/webhooks/WH-1")
	if strings.Contains(string(rec2.Body), `"value"`) {
		t.Fatalf("webhook remove patch must omit value field, got: %s", string(rec2.Body))
	}
	whList, err := c2.ListWebhooks(ctx, &webhooks.WebhooksListParams{AnchorType: new(webhooks.WebhooksListParamsAnchorTypeAPPLICATION)})
	if err != nil || len(whList.Webhooks) != 1 {
		t.Fatalf("ListWebhooks err=%v list=%+v", err, whList)
	}
	assertReq(t, rec2, http.MethodGet, "/v1/notifications/webhooks")
	if rec2.Query != "anchor_type=APPLICATION" {
		t.Fatalf("unexpected query: %q", rec2.Query)
	}
	if err := c2.DeleteWebhook(ctx, "WH-1"); err != nil {
		t.Fatal(err)
	}
	assertReq(t, rec2, http.MethodDelete, "/v1/notifications/webhooks/WH-1")
	whET, err := c2.ListWebhookEventTypes(ctx, "WH-1")
	if err != nil || len(whET.EventTypes) != 1 {
		t.Fatalf("ListWebhookEventTypes err=%v list=%+v", err, whET)
	}
	assertReq(t, rec2, http.MethodGet, "/v1/notifications/webhooks/WH-1/event-types")
	if _, err := c2.GetWebhookEventTypes(ctx); err != nil {
		t.Fatal(err)
	}
	assertReq(t, rec2, http.MethodGet, "/v1/notifications/webhooks-event-types")
	evList, err := c2.ListWebhookEvents(ctx, &webhooks.WebhooksEventsListParams{PageSize: new(10)})
	if err != nil || len(evList.Events) != 1 {
		t.Fatalf("ListWebhookEvents err=%v list=%+v", err, evList)
	}
	assertReq(t, rec2, http.MethodGet, "/v1/notifications/webhooks-events")
	if _, err := c2.GetWebhookEvent(ctx, "EV-1"); err != nil {
		t.Fatal(err)
	}
	assertReq(t, rec2, http.MethodGet, "/v1/notifications/webhooks-events/EV-1")
	if _, err := c2.ResendWebhookEvent(ctx, "EV-1", &webhooks.EventResend{WebhookIds: webhooks.WebhookIdsList{"WH-1"}}); err != nil {
		t.Fatal(err)
	}
	assertReq(t, rec2, http.MethodPost, "/v1/notifications/webhooks-events/EV-1/resend")
	if _, err := c2.SimulateWebhookEvent(ctx, webhooks.SimulateEvent{EventType: EventPaymentCaptureCompleted, WebhookID: new("WH-1")}); err != nil {
		t.Fatal(err)
	}
	assertReq(t, rec2, http.MethodPost, "/v1/notifications/simulate-event")
}
