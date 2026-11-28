package paypal

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/adaptyteam/paypal/v5/invoicing"
	"github.com/adaptyteam/paypal/v5/orders"
	"github.com/adaptyteam/paypal/v5/payments"
	"github.com/adaptyteam/paypal/v5/payouts"
	"github.com/adaptyteam/paypal/v5/products"
	"github.com/adaptyteam/paypal/v5/subscriptions"
	"github.com/adaptyteam/paypal/v5/webhooks"
)

// Golden payload contract tests guard against codegen regressions (such as
// cross-spec schema overwrites, timestamp parse failures, or dropped nested
// fields) while using lenient unmarshaling so undocumented fields PayPal
// returns in production (e.g. invoice.unilateral / caller_type) do not break
// decoding.

func mustReadFixture(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", path, err)
	}
	return b
}

func TestGoldenOrdersV2GetResponse(t *testing.T) {
	var o orders.Order
	if err := json.Unmarshal(mustReadFixture(t, "testdata/orders_v2_get_response.json"), &o); err != nil {
		t.Fatalf("unmarshal order: %v", err)
	}

	if o.ID == nil || *o.ID != "5O190127TN364715T" {
		t.Fatalf("unexpected ID: %v", o.ID)
	}
	if o.Status == nil || *o.Status != orders.OrderStatusCOMPLETED {
		t.Fatalf("unexpected Status: %v", o.Status)
	}

	// Vault persistency attributes on PaymentSource.Paypal (previously wiped by vault_v3 overwrite)
	if o.PaymentSource == nil || o.PaymentSource.Paypal == nil {
		t.Fatal("missing PaymentSource.Paypal")
	}
	pp := o.PaymentSource.Paypal
	if pp.EmailAddress == nil || *pp.EmailAddress != "buyer@personal.example.com" {
		t.Fatalf("unexpected email: %v", pp.EmailAddress)
	}
	if pp.Attributes == nil || pp.Attributes.Vault == nil || pp.Attributes.Vault.ID == nil || *pp.Attributes.Vault.ID != "VT-abc12345" {
		t.Fatalf("missing vaulted PayPal token ID: %+v", pp.Attributes)
	}
	if o.VaultID() != "VT-abc12345" {
		t.Fatalf("Order.VaultID() = %q, want VT-abc12345", o.VaultID())
	}
	if pp.Attributes.Vault.Customer == nil || pp.Attributes.Vault.Customer.ID == nil || *pp.Attributes.Vault.Customer.ID != "CUST-xyz789" {
		t.Fatalf("missing vaulted customer: %+v", pp.Attributes.Vault.Customer)
	}

	// PurchaseUnits[].Items fields (previously wiped by invoicing_v2 overwrite)
	if len(o.PurchaseUnits) != 1 || len(o.PurchaseUnits[0].Items) != 1 {
		t.Fatalf("unexpected purchase_units/items: %+v", o.PurchaseUnits)
	}
	item := o.PurchaseUnits[0].Items[0]
	if item.Sku == nil || *item.Sku != "sku01" ||
		item.Category == nil || *item.Category != orders.ItemCategoryPHYSICALGOODS ||
		item.URL == nil || *item.URL != "https://example.com/products/tshirt" ||
		item.ImageURL == nil || *item.ImageURL != "https://example.com/images/tshirt.png" {
		t.Fatalf("order item fields lost: %+v", item)
	}

	// Payments.Captures & Links
	pu := o.PurchaseUnits[0]
	if pu.Payments == nil || len(pu.Payments.Captures) != 1 || pu.Payments.Captures[0].ID == nil || *pu.Payments.Captures[0].ID != "3C679366HH908993F" {
		t.Fatalf("captures missing: %+v", pu.Payments)
	}
	if len(o.Links) != 1 || o.Links[0].EncType == nil || *o.Links[0].EncType != "application/json" {
		t.Fatalf("links encType lost: %+v", o.Links)
	}
	if _, err := ParsePayPalTime(o.CreateTime); err != nil {
		t.Fatalf("ParsePayPalTime(CreateTime): %v", err)
	}
}

func TestGoldenInvoicingV2RealSandboxResponse(t *testing.T) {
	// Real PayPal sandbox invoice JSON containing undocumented fields
	// (unilateral, caller_type, additional_data, category_code, group_draft, viewed_by_recipient).
	var inv invoicing.Invoice
	if err := json.Unmarshal(mustReadFixture(t, "testdata/invoicing_v2_get_response.json"), &inv); err != nil {
		t.Fatalf("unmarshal real sandbox invoice: %v", err)
	}

	if inv.ID == nil || *inv.ID != "INV2-XFXV-YW42-ZANU-4F33" {
		t.Fatalf("unexpected ID: %v", inv.ID)
	}
	if inv.Status == nil || *inv.Status != invoicing.InvoiceStatusDRAFT {
		t.Fatalf("unexpected Status: %v", inv.Status)
	}

	// Invoice.Amount.Breakdown (previously silently zeroed by payments_v2 overwrite!)
	if inv.Amount == nil || inv.Amount.Breakdown == nil {
		t.Fatal("missing Amount.Breakdown")
	}
	bd := inv.Amount.Breakdown
	if bd.ItemTotal == nil || bd.ItemTotal.Value != "60.00" {
		t.Fatalf("ItemTotal lost: %+v", bd.ItemTotal)
	}
	if bd.Custom == nil || bd.Custom.Label != "Packing Charges" || bd.Custom.Amount == nil || bd.Custom.Amount.Value != "10.00" {
		t.Fatalf("Custom amount lost: %+v", bd.Custom)
	}
	if bd.Discount == nil || bd.Discount.ItemDiscount == nil || bd.Discount.ItemDiscount.Value != "-7.50" {
		t.Fatalf("Discount lost: %+v", bd.Discount)
	}
	if bd.Shipping == nil || bd.Shipping.Tax == nil || bd.Shipping.Tax.Name != "Sales Tax" {
		t.Fatalf("Shipping tax lost: %+v", bd.Shipping)
	}
	if bd.TaxTotal == nil || bd.TaxTotal.Value != "4.34" {
		t.Fatalf("TaxTotal lost: %+v", bd.TaxTotal)
	}
}

func TestGoldenSubscriptionsV1GetAndTransactions(t *testing.T) {
	var sub subscriptions.Subscription
	if err := json.Unmarshal(mustReadFixture(t, "testdata/subscriptions_v1_get_response.json"), &sub); err != nil {
		t.Fatalf("unmarshal subscription: %v", err)
	}

	if sub.ID == nil || *sub.ID != "I-BW452GLLEP1G" || sub.Status == nil || *sub.Status != subscriptions.SubscriptionStatusACTIVE {
		t.Fatalf("unexpected subscription header: id=%v status=%v", sub.ID, sub.Status)
	}
	if sub.PlanOverridden == nil || !*sub.PlanOverridden {
		t.Fatal("PlanOverridden lost")
	}
	// Subscriber.PaymentSource.Card.BillingAddress (previously lost when checkout_orders_v2 overwrote payment_source_response)
	if sub.Subscriber == nil || sub.Subscriber.PaymentSource == nil || sub.Subscriber.PaymentSource.Card == nil || sub.Subscriber.PaymentSource.Card.BillingAddress == nil {
		t.Fatalf("Subscriber card billing_address lost: %+v", sub.Subscriber)
	}
	if sub.Subscriber.PaymentSource.Card.BillingAddress.PostalCode == nil || *sub.Subscriber.PaymentSource.Card.BillingAddress.PostalCode != "95131" {
		t.Fatalf("unexpected billing postal code: %+v", sub.Subscriber.PaymentSource.Card.BillingAddress)
	}
	// Plan.BillingCycles[0].Frequency & PricingScheme.FixedPrice (previously wiped by vault_v3/orders_v2)
	if sub.Plan == nil || len(sub.Plan.BillingCycles) != 1 {
		t.Fatalf("Plan.BillingCycles lost: %+v", sub.Plan)
	}
	bc := sub.Plan.BillingCycles[0]
	if bc.Frequency.IntervalUnit != subscriptions.FrequencyIntervalUnitMONTH {
		t.Fatalf("BillingCycle.Frequency lost: %+v", bc.Frequency)
	}
	if bc.PricingScheme == nil || bc.PricingScheme.FixedPrice == nil || bc.PricingScheme.FixedPrice.Value != "29.99" {
		t.Fatalf("PricingScheme.FixedPrice lost: %+v", bc.PricingScheme)
	}
	if sub.BillingInfo == nil || sub.BillingInfo.OutstandingBalance.CurrencyCode != "USD" || sub.BillingInfo.LastFailedPayment == nil || sub.BillingInfo.LastFailedPayment.Amount.Value != "29.99" {
		t.Fatalf("BillingInfo fields lost: %+v", sub.BillingInfo)
	}

	// Transactions: AmountWithBreakdown (previously silently zeroed by payments_v2 overwrite!)
	var txList subscriptions.TransactionsList
	if err := json.Unmarshal(mustReadFixture(t, "testdata/subscriptions_v1_transactions_response.json"), &txList); err != nil {
		t.Fatalf("unmarshal subscription transactions: %v", err)
	}
	if len(txList.Transactions) != 1 {
		t.Fatalf("missing transactions: %+v", txList)
	}
	tx := txList.Transactions[0]
	if tx.AmountWithBreakdown.GrossAmount.Value != "29.99" ||
		tx.AmountWithBreakdown.FeeAmount == nil || tx.AmountWithBreakdown.FeeAmount.Value != "1.17" ||
		tx.AmountWithBreakdown.NetAmount == nil || tx.AmountWithBreakdown.NetAmount.Value != "26.32" {
		t.Fatalf("subscription transaction AmountWithBreakdown lost: %+v", tx.AmountWithBreakdown)
	}
}

func TestGoldenPayoutsAndWebhooksColonlessTimestamps(t *testing.T) {
	// Payouts batch with +0000 time_processed and v1 Error.InformationLink
	var pb payouts.PayoutBatch
	if err := json.Unmarshal(mustReadFixture(t, "testdata/payouts_v1_get_response.json"), &pb); err != nil {
		t.Fatalf("unmarshal payout batch: %v", err)
	}
	if pb.BatchHeader == nil || pb.BatchHeader.BatchStatus != payouts.BatchEnumSUCCESS || pb.BatchHeader.TimeCreated == nil {
		t.Fatalf("unexpected payout batch header: %+v", pb.BatchHeader)
	}
	if len(pb.Items) != 1 {
		t.Fatalf("missing payout items: %+v", pb.Items)
	}
	it := pb.Items[0]
	if it.TimeProcessed == nil || *it.TimeProcessed != "2017-11-01T23:08:43+0000" {
		t.Fatalf("payout time_processed lost: %v", it.TimeProcessed)
	}
	if _, err := ParsePayPalTime(it.TimeProcessed); err != nil {
		t.Fatalf("ParsePayPalTime(payout time_processed): %v", err)
	}
	if it.Errors == nil || it.Errors.Name != "RECEIVER_UNREGISTERED" || it.Errors.InformationLink == nil || *it.Errors.InformationLink == "" {
		t.Fatalf("payout item Errors.InformationLink lost: %+v", it.Errors)
	}

	// Webhook event with colonless +0000 create_time
	rawWebhook := mustReadFixture(t, "testdata/webhooks_v1_event.json")
	var ev webhooks.Event
	if err := json.Unmarshal(rawWebhook, &ev); err != nil {
		t.Fatalf("unmarshal webhook event: %v", err)
	}
	if ev.CreateTime == nil || *ev.CreateTime != "2024-03-15T10:00:00+0000" {
		t.Fatalf("unexpected webhook create_time: %v", ev.CreateTime)
	}
	if _, err := ParsePayPalTime(ev.CreateTime); err != nil {
		t.Fatalf("ParsePayPalTime(webhook create_time): %v", err)
	}
	if ev.Resource["id"] != "3C679366HH908993F" {
		t.Fatalf("unexpected webhook resource: %+v", ev.Resource)
	}

	// Typed webhook decoding directly into payments.Capture2 without map[string]any round-trip
	rawEv, err := ParseWebhookEvent(rawWebhook)
	if err != nil {
		t.Fatalf("ParseWebhookEvent: %v", err)
	}
	if rawEv.EventType != EventPaymentCaptureCompleted {
		t.Fatalf("unexpected EventType: %q", rawEv.EventType)
	}
	capRes, err := DecodeWebhookResource[payments.Capture2](rawEv)
	if err != nil {
		t.Fatalf("DecodeWebhookResource[payments.Capture2]: %v", err)
	}
	if capRes.ID == nil || *capRes.ID != "3C679366HH908993F" || capRes.Status == nil || *capRes.Status != payments.Capture2StatusCOMPLETED || capRes.Amount == nil || capRes.Amount.Value != "100.00" {
		t.Fatalf("unexpected decoded capture resource: %+v", capRes)
	}
	if _, err := ParseWebhookEvent(nil); err == nil {
		t.Fatal("expected error for empty webhook payload")
	}
	if _, err := DecodeWebhookResource[payments.Capture2](nil); err == nil {
		t.Fatal("expected error for nil RawWebhookEvent")
	}
	if _, err := DecodeWebhookResource[payments.Capture2](&RawWebhookEvent{Resource: json.RawMessage("null")}); err == nil {
		t.Fatal("expected error for null webhook resource")
	}
}

func TestGoldenRealSandboxCaptures(t *testing.T) {
	// Real PayPal Sandbox Orders v2 GET response (includes empty breakdown: {})
	var ord orders.Order
	if err := json.Unmarshal(mustReadFixture(t, "testdata/orders_v2_sandbox_get_response.json"), &ord); err != nil {
		t.Fatalf("unmarshal sandbox order: %v", err)
	}
	if ord.ID == nil || *ord.ID != "035908603B653913A" ||
		ord.Intent == nil || *ord.Intent != orders.CheckoutPaymentIntentCAPTURE ||
		ord.Status == nil || *ord.Status != orders.OrderStatusCREATED ||
		len(ord.PurchaseUnits) != 1 || ord.PurchaseUnits[0].Amount == nil || ord.PurchaseUnits[0].Amount.Value != "10.00" ||
		len(ord.Links) != 4 {
		t.Fatalf("unexpected sandbox order decode: %+v", ord)
	}

	// Real PayPal Sandbox Catalog Products v1 GET response
	var prod products.Product
	if err := json.Unmarshal(mustReadFixture(t, "testdata/products_v1_sandbox_get_response.json"), &prod); err != nil {
		t.Fatalf("unmarshal sandbox product: %v", err)
	}
	if prod.ID == nil || *prod.ID != "PROD-1S980807PT248845S" ||
		prod.Type == nil || *prod.Type != products.ProductTypeSERVICE ||
		len(prod.Links) != 2 {
		t.Fatalf("unexpected sandbox product decode: %+v", prod)
	}

	// Real PayPal Sandbox Billing Plan v1 GET response (includes undocumented
	// payment_preferences.service_type, single-decimal "0.0" setup_fee, total_cycles: 0)
	var plan subscriptions.Plan
	if err := json.Unmarshal(mustReadFixture(t, "testdata/plans_v1_sandbox_get_response.json"), &plan); err != nil {
		t.Fatalf("unmarshal sandbox plan: %v", err)
	}
	if plan.ID == nil || *plan.ID != "P-18H88345L0768650KNMFT2CQ" ||
		plan.Status == nil || *plan.Status != subscriptions.PlanStatusACTIVE ||
		len(plan.BillingCycles) != 1 ||
		plan.BillingCycles[0].TotalCycles == nil || *plan.BillingCycles[0].TotalCycles != 0 ||
		plan.BillingCycles[0].PricingScheme == nil || plan.BillingCycles[0].PricingScheme.FixedPrice == nil || plan.BillingCycles[0].PricingScheme.FixedPrice.Value != "9.99" ||
		plan.PaymentPreferences == nil || plan.PaymentPreferences.SetupFee == nil || plan.PaymentPreferences.SetupFee.Value != "0.0" ||
		len(plan.Links) != 3 {
		t.Fatalf("unexpected sandbox plan decode: %+v", plan)
	}

	// Real PayPal Sandbox Subscription v1 GET (?fields=plan) response
	var sub subscriptions.Subscription
	if err := json.Unmarshal(mustReadFixture(t, "testdata/subscriptions_v1_sandbox_get_response.json"), &sub); err != nil {
		t.Fatalf("unmarshal sandbox subscription: %v", err)
	}
	if sub.ID == nil || *sub.ID != "I-1YGBAX34FC6K" ||
		sub.Status == nil || *sub.Status != subscriptions.SubscriptionStatusAPPROVALPENDING ||
		sub.PlanID == nil || *sub.PlanID != "P-9FC01858TL7507157NMFT3LI" ||
		sub.Plan == nil || len(sub.Plan.BillingCycles) != 1 ||
		sub.Plan.BillingCycles[0].PricingScheme == nil || sub.Plan.BillingCycles[0].PricingScheme.FixedPrice == nil ||
		sub.Plan.BillingCycles[0].PricingScheme.FixedPrice.Value != "9.99" ||
		len(sub.Links) != 3 {
		t.Fatalf("unexpected sandbox subscription decode: %+v", sub)
	}
}

// TestOpenAPIMethodParity parses every spec-backed domain file's Go AST and
// verifies each Client method's HTTP verb, OpenAPI route template, path
// argument count, query parameter usage, and 2xx empty-body handling against
// the verbatim OpenAPI JSON specification under openapi/.
func TestOpenAPIMethodParity(t *testing.T) {
	domainSpecs := []struct {
		goFile   string
		specFile string
	}{
		{"orders.go", "openapi/checkout_orders_v2.json"},
		{"payments.go", "openapi/payments_payment_v2.json"},
		{"subscriptions.go", "openapi/billing_subscriptions_v1.json"},
		{"products.go", "openapi/catalogs_products_v1.json"},
		{"invoicing.go", "openapi/invoicing_v2.json"},
		{"payouts.go", "openapi/payments_payouts_batch_v1.json"},
		{"webhooks.go", "openapi/notifications_webhooks_v1.json"},
		{"webprofiles.go", "openapi/payment-experience_web_experience_profiles_v1.json"},
		{"transactions.go", "openapi/reporting_transactions_v1.json"},
		{"vault.go", "openapi/vault_payment_tokens_v3.json"},
	}

	httpMethods := map[string]string{
		"MethodGet":    "get",
		"MethodPost":   "post",
		"MethodPut":    "put",
		"MethodPatch":  "patch",
		"MethodDelete": "delete",
	}

	type oasParam struct {
		Ref  string `json:"$ref"`
		Name string `json:"name"`
		In   string `json:"in"`
	}
	type oasResponse struct {
		Ref     string         `json:"$ref"`
		Content map[string]any `json:"content"`
	}
	type oasOperation struct {
		Parameters []oasParam             `json:"parameters"`
		Responses  map[string]oasResponse `json:"responses"`
	}
	type oasDoc struct {
		Paths      map[string]map[string]json.RawMessage `json:"paths"`
		Components struct {
			Parameters map[string]oasParam    `json:"parameters"`
			Responses  map[string]oasResponse `json:"responses"`
		} `json:"components"`
	}

	resolveParam := func(doc *oasDoc, p oasParam) oasParam {
		if strings.HasPrefix(p.Ref, "#/components/parameters/") {
			key := strings.TrimPrefix(p.Ref, "#/components/parameters/")
			if target, ok := doc.Components.Parameters[key]; ok {
				return target
			}
		}
		return p
	}
	resolveResp := func(doc *oasDoc, r oasResponse) oasResponse {
		if strings.HasPrefix(r.Ref, "#/components/responses/") {
			key := strings.TrimPrefix(r.Ref, "#/components/responses/")
			if target, ok := doc.Components.Responses[key]; ok {
				return target
			}
		}
		return r
	}

	fset := token.NewFileSet()
	checkedMethods := 0

	for _, ds := range domainSpecs {
		var doc oasDoc
		if err := json.Unmarshal(mustReadFixture(t, ds.specFile), &doc); err != nil {
			t.Fatalf("parse %s: %v", ds.specFile, err)
		}

		f, err := parser.ParseFile(fset, ds.goFile, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", ds.goFile, err)
		}

		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || !fn.Name.IsExported() {
				continue
			}
			// VerifyWebhookSignature and VerifyWebhook delegate directly to VerifyWebhookSignaturePayload.
			if fn.Name.Name == "VerifyWebhookSignature" || fn.Name.Name == "VerifyWebhook" {
				continue
			}

			foundCall := false
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || (sel.Sel.Name != "do" && sel.Sel.Name != "doOptional") {
					return true
				}
				foundCall = true
				checkedMethods++

				if len(call.Args) < 8 {
					t.Errorf("%s:%s: expected at least 8 args to c.%s, got %d", ds.goFile, fn.Name.Name, sel.Sel.Name, len(call.Args))
					return false
				}

				// Arg 1: opName string literal
				opLit, ok := call.Args[1].(*ast.BasicLit)
				if !ok || opLit.Kind != token.STRING {
					t.Errorf("%s:%s: opName must be a string literal", ds.goFile, fn.Name.Name)
					return false
				}
				opName, _ := strconv.Unquote(opLit.Value)
				if opName != fn.Name.Name && !strings.HasPrefix(fn.Name.Name, opName) {
					t.Errorf("%s:%s: opName %q does not match method name", ds.goFile, fn.Name.Name, opName)
				}

				// Arg 2: http.Method*
				methodSel, ok := call.Args[2].(*ast.SelectorExpr)
				if !ok {
					t.Errorf("%s:%s: HTTP method must be http.Method* constant", ds.goFile, fn.Name.Name)
					return false
				}
				verb, ok := httpMethods[methodSel.Sel.Name]
				if !ok {
					t.Errorf("%s:%s: unsupported HTTP method constant %q", ds.goFile, fn.Name.Name, methodSel.Sel.Name)
					return false
				}

				// Arg 3: routeTemplate string literal
				routeLit, ok := call.Args[3].(*ast.BasicLit)
				if !ok || routeLit.Kind != token.STRING {
					t.Errorf("%s:%s: routeTemplate must be a string literal", ds.goFile, fn.Name.Name)
					return false
				}
				route, _ := strconv.Unquote(routeLit.Value)

				pathItem, ok := doc.Paths[route]
				if !ok {
					t.Errorf("%s:%s: route %q not found in %s", ds.goFile, fn.Name.Name, route, ds.specFile)
					return false
				}
				rawOp, ok := pathItem[verb]
				if !ok {
					t.Errorf("%s:%s: %s %q not found in %s", ds.goFile, fn.Name.Name, strings.ToUpper(verb), route, ds.specFile)
					return false
				}

				var op oasOperation
				if err := json.Unmarshal(rawOp, &op); err != nil {
					t.Errorf("%s:%s: unmarshal spec op %s %s: %v", ds.goFile, fn.Name.Name, verb, route, err)
					return false
				}

				// Collect path-level and op-level parameters
				var allParams []oasParam
				if rawPathParams, ok := pathItem["parameters"]; ok {
					var pp []oasParam
					_ = json.Unmarshal(rawPathParams, &pp)
					allParams = append(allParams, pp...)
				}
				allParams = append(allParams, op.Parameters...)

				pathParamNames := map[string]bool{}
				hasQueryParams := false
				for _, p := range allParams {
					p = resolveParam(&doc, p)
					switch p.In {
					case "path":
						pathParamNames[p.Name] = true
					case "query":
						hasQueryParams = true
					}
				}

				// Arg 4: pathArgs count vs {placeholder} count & names
				var placeholders []string
				for rest := route; ; {
					open := strings.IndexByte(rest, '{')
					if open < 0 {
						break
					}
					rest = rest[open+1:]
					closeIdx := strings.IndexByte(rest, '}')
					if closeIdx < 0 {
						t.Errorf("%s:%s: malformed route %q", ds.goFile, fn.Name.Name, route)
						break
					}
					placeholders = append(placeholders, rest[:closeIdx])
					rest = rest[closeIdx+1:]
				}

				argCount := 0
				if id, isIdent := call.Args[4].(*ast.Ident); isIdent && id.Name == "nil" {
					argCount = 0
				} else if comp, isComp := call.Args[4].(*ast.CompositeLit); isComp {
					argCount = len(comp.Elts)
				} else {
					t.Errorf("%s:%s: pathArgs must be nil or []string{...}", ds.goFile, fn.Name.Name)
				}
				if argCount != len(placeholders) {
					t.Errorf("%s:%s: pathArgs count=%d != placeholders=%d in %q", ds.goFile, fn.Name.Name, argCount, len(placeholders), route)
				}
				for _, ph := range placeholders {
					if !pathParamNames[ph] {
						t.Errorf("%s:%s: placeholder {%s} in %q not declared as path parameter in %s", ds.goFile, fn.Name.Name, ph, route, ds.specFile)
					}
				}

				// Arg 5: queryParams passed only if spec declares query params
				if id, isIdent := call.Args[5].(*ast.Ident); !isIdent || id.Name != "nil" {
					if !hasQueryParams {
						t.Errorf("%s:%s: passes queryParams but %s %s declares no query parameters in %s", ds.goFile, fn.Name.Name, strings.ToUpper(verb), route, ds.specFile)
					}
				}

				// Arg 7: out vs 2xx response bodies
				outIsNil := false
				if id, isIdent := call.Args[7].(*ast.Ident); isIdent && id.Name == "nil" {
					outIsNil = true
				}
				hasBody2xx, hasEmpty2xx := false, false
				for code, r := range op.Responses {
					if !strings.HasPrefix(code, "2") {
						continue
					}
					r = resolveResp(&doc, r)
					if len(r.Content) > 0 {
						hasBody2xx = true
					} else {
						hasEmpty2xx = true
					}
				}
				if !hasBody2xx && !outIsNil {
					t.Errorf("%s:%s: %s %s has only empty 2xx responses in %s, expected out=nil", ds.goFile, fn.Name.Name, strings.ToUpper(verb), route, ds.specFile)
				}
				if hasBody2xx && hasEmpty2xx && sel.Sel.Name != "doOptional" {
					t.Errorf("%s:%s: %s %s has mixed body/empty 2xx responses in %s, must use c.doOptional", ds.goFile, fn.Name.Name, strings.ToUpper(verb), route, ds.specFile)
				}

				return false
			})

			if !foundCall {
				t.Errorf("%s:%s: exported Client method did not call c.do or c.doOptional", ds.goFile, fn.Name.Name)
			}
		}
	}

	if checkedMethods < 50 {
		t.Fatalf("expected at least 50 wrapped domain methods checked, got %d", checkedMethods)
	}
}
