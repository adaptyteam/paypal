package paypal

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCaptureOrderResponsePaymentSourceVaulted(t *testing.T) {
	paymentSourceJSON := `{
		"paypal": {
			"email_address": "buyer@example.com",
			"account_id": "QYR5Z8XDVJNXQ",
			"account_status": "VERIFIED",
			"name": {
				"given_name": "Jane",
				"surname": "Doe"
			},
			"phone_type": "MOBILE",
			"phone_number": {
				"national_number": "4085551234"
			},
			"birth_date": "1990-05-15",
			"business_name": "Doe LLC",
			"tax_info": {
				"tax_id": "12345678909",
				"tax_id_type": "BR_CPF"
			},
			"address": {
				"address_line_1": "2211 N First Street",
				"address_line_2": "Building 17",
				"admin_area_1": "CA",
				"admin_area_2": "San Jose",
				"postal_code": "95131",
				"country_code": "US"
			},
			"stored_credential": {
				"payment_initiator": "CUSTOMER",
				"usage": "FIRST",
				"usage_pattern": "RECURRING_PREPAID"
			},
			"experience_status": "APPROVED",
			"attributes": {
				"vault": {
					"id": "8kk8451t",
					"status": "VAULTED",
					"customer": {
						"id": "123456789",
						"merchant_customer_id": "merchant-cust-42",
						"email_address": "buyer@example.com",
						"phone": {
							"phone_type": "MOBILE",
							"phone_number": {
								"national_number": "4085551234"
							}
						},
						"name": {
							"given_name": "Jane",
							"surname": "Doe"
						}
					},
					"links": [
						{
							"href": "https://api-m.paypal.com/v3/vault/payment-tokens/8kk8451t",
							"rel": "self",
							"method": "GET"
						},
						{
							"href": "https://api-m.paypal.com/v3/vault/payment-tokens/8kk8451t",
							"rel": "delete",
							"method": "DELETE"
						}
					]
				}
			}
		}
	}`
	raw := `{
		"id": "5O190127TN364715T",
		"status": "COMPLETED",
		"payment_source": ` + paymentSourceJSON + `,
		"payer": {
			"name": {
				"given_name": "Jane",
				"surname": "Doe"
			},
			"email_address": "buyer@example.com",
			"payer_id": "QYR5Z8XDVJNXQ"
		},
		"purchase_units": [
			{
				"reference_id": "default",
				"payments": {
					"captures": [
						{
							"id": "3C679366HH908993F",
							"status": "COMPLETED",
							"amount": {
								"currency_code": "USD",
								"value": "19.99"
							}
						}
					]
				}
			}
		]
	}`

	var resp CaptureOrderResponse
	require.NoError(t, json.Unmarshal([]byte(raw), &resp))

	assert.Equal(t, "5O190127TN364715T", resp.ID)
	assert.Equal(t, OrderStatusCompleted, resp.Status)
	require.NotNil(t, resp.PaymentSource)
	require.NotNil(t, resp.PaymentSource.Paypal)

	pp := resp.PaymentSource.Paypal
	assert.Equal(t, "buyer@example.com", pp.EmailAddress)
	assert.Equal(t, "QYR5Z8XDVJNXQ", pp.AccountID)
	assert.Equal(t, "VERIFIED", pp.AccountStatus)
	require.NotNil(t, pp.Name)
	assert.Equal(t, "Jane", pp.Name.GivenName)
	assert.Equal(t, "Doe", pp.Name.Surname)
	assert.Equal(t, "MOBILE", pp.PhoneType)
	require.NotNil(t, pp.PhoneNumber)
	assert.Equal(t, "4085551234", pp.PhoneNumber.NationalNumber)
	assert.Equal(t, "1990-05-15", pp.BirthDate)
	assert.Equal(t, "Doe LLC", pp.BusinessName)
	require.NotNil(t, pp.TaxInfo)
	assert.Equal(t, "12345678909", pp.TaxInfo.TaxID)
	assert.Equal(t, "BR_CPF", pp.TaxInfo.TaxIDType)
	require.NotNil(t, pp.Address)
	assert.Equal(t, "2211 N First Street", pp.Address.AddressLine1)
	assert.Equal(t, "Building 17", pp.Address.AddressLine2)
	assert.Equal(t, "CA", pp.Address.AdminArea1)
	assert.Equal(t, "San Jose", pp.Address.AdminArea2)
	assert.Equal(t, "95131", pp.Address.PostalCode)
	assert.Equal(t, "US", pp.Address.CountryCode)
	require.NotNil(t, pp.StoredCredential)
	assert.Equal(t, "CUSTOMER", pp.StoredCredential.PaymentInitiator)
	assert.Equal(t, "FIRST", pp.StoredCredential.Usage)
	assert.Equal(t, "RECURRING_PREPAID", pp.StoredCredential.UsagePattern)
	assert.Equal(t, "APPROVED", pp.ExperienceStatus)

	require.NotNil(t, pp.Attributes)
	require.NotNil(t, pp.Attributes.Vault)
	vault := pp.Attributes.Vault
	assert.Equal(t, "8kk8451t", vault.ID)
	assert.Equal(t, VaultStatusVaulted, vault.Status)
	require.NotNil(t, vault.Customer)
	assert.Equal(t, "123456789", vault.Customer.ID)
	assert.Equal(t, "merchant-cust-42", vault.Customer.MerchantCustomerID)
	assert.Equal(t, "buyer@example.com", vault.Customer.EmailAddress)
	require.NotNil(t, vault.Customer.Phone)
	assert.Equal(t, "MOBILE", vault.Customer.Phone.PhoneType)
	require.NotNil(t, vault.Customer.Phone.PhoneNumber)
	assert.Equal(t, "4085551234", vault.Customer.Phone.PhoneNumber.NationalNumber)
	require.NotNil(t, vault.Customer.Name)
	assert.Equal(t, "Jane", vault.Customer.Name.GivenName)
	assert.Equal(t, "Doe", vault.Customer.Name.Surname)
	require.Len(t, vault.Links, 2)
	assert.Equal(t, "self", vault.Links[0].Rel)
	assert.Equal(t, "GET", vault.Links[0].Method)
	assert.Equal(t, "https://api-m.paypal.com/v3/vault/payment-tokens/8kk8451t", vault.Links[0].Href)
	assert.Equal(t, "delete", vault.Links[1].Rel)
	assert.Equal(t, "DELETE", vault.Links[1].Method)

	// Re-marshaling must round-trip payment_source cleanly without leaking
	// request-only fields (store_in_vault, vault_id), unset fields (charge_pattern),
	// or empty nested objects.
	psMarshaled, err := json.Marshal(resp.PaymentSource)
	require.NoError(t, err)
	assert.JSONEq(t, paymentSourceJSON, string(psMarshaled))

	marshaled, err := json.Marshal(&resp)
	require.NoError(t, err)
	assert.NotContains(t, string(marshaled), "store_in_vault")
	assert.NotContains(t, string(marshaled), "vault_id")
}

func TestCaptureOrderResponseNonPaypalPaymentSource(t *testing.T) {
	// Unmodeled payment_source variants (e.g. card) must decode cleanly without error
	// and leave PaymentSource.Paypal nil.
	raw := `{
		"id": "5O190127TN364715T",
		"status": "COMPLETED",
		"payment_source": {
			"card": {
				"last_digits": "1111",
				"brand": "VISA"
			}
		}
	}`

	var resp CaptureOrderResponse
	require.NoError(t, json.Unmarshal([]byte(raw), &resp))
	assert.Equal(t, "5O190127TN364715T", resp.ID)
	assert.Equal(t, OrderStatusCompleted, resp.Status)
	require.NotNil(t, resp.PaymentSource)
	assert.Nil(t, resp.PaymentSource.Paypal)
}

func TestCaptureOrderResponsePaymentSourceAsyncApprovedAndOmitEmpty(t *testing.T) {
	// When vaulting finishes asynchronously, PayPal returns status "APPROVED"
	// with no vault.id and no customer yet.
	raw := `{
		"id": "5O190127TN364715T",
		"status": "COMPLETED",
		"payment_source": {
			"paypal": {
				"email_address": "buyer@example.com",
				"attributes": {
					"vault": {
						"status": "APPROVED"
					}
				}
			}
		}
	}`

	var resp CaptureOrderResponse
	require.NoError(t, json.Unmarshal([]byte(raw), &resp))

	require.NotNil(t, resp.PaymentSource)
	require.NotNil(t, resp.PaymentSource.Paypal)
	require.NotNil(t, resp.PaymentSource.Paypal.Attributes)
	require.NotNil(t, resp.PaymentSource.Paypal.Attributes.Vault)

	vault := resp.PaymentSource.Paypal.Attributes.Vault
	assert.Equal(t, VaultStatusApproved, vault.Status)
	assert.Empty(t, vault.ID)
	assert.Nil(t, vault.Customer)
	assert.Nil(t, vault.Links)
	assert.Nil(t, resp.PaymentSource.Paypal.Name)
	assert.Nil(t, resp.PaymentSource.Paypal.Address)
	assert.Nil(t, resp.PaymentSource.Paypal.PhoneNumber)
	assert.Nil(t, resp.PaymentSource.Paypal.TaxInfo)
	assert.Nil(t, resp.PaymentSource.Paypal.StoredCredential)

	// Marshaling back omits every unset field and empty struct.
	marshaled, err := json.Marshal(&resp)
	require.NoError(t, err)
	assert.JSONEq(t, raw, string(marshaled))

	// Nil PaymentSource is omitted completely.
	emptyResp := CaptureOrderResponse{
		ID:     "5O190127TN364715T",
		Status: OrderStatusCompleted,
	}
	marshaledEmpty, err := json.Marshal(&emptyResp)
	require.NoError(t, err)
	assert.JSONEq(t, `{"id":"5O190127TN364715T","status":"COMPLETED"}`, string(marshaledEmpty))
}

func TestCaptureOrderResponsePaymentSourceLegacyCreated(t *testing.T) {
	// Matches PayPal's Orders v2 minimal vault capture example (orders_capture_vault_wallet).
	raw := `{
		"id": "5O190127TN364715T",
		"payment_source": {
			"paypal": {
				"attributes": {
					"vault": {
						"id": "m6yd4yw",
						"status": "CREATED"
					}
				}
			}
		}
	}`

	var resp CaptureOrderResponse
	require.NoError(t, json.Unmarshal([]byte(raw), &resp))
	require.NotNil(t, resp.PaymentSource)
	require.NotNil(t, resp.PaymentSource.Paypal)
	require.NotNil(t, resp.PaymentSource.Paypal.Attributes)
	require.NotNil(t, resp.PaymentSource.Paypal.Attributes.Vault)
	assert.Equal(t, "m6yd4yw", resp.PaymentSource.Paypal.Attributes.Vault.ID)
	assert.Equal(t, VaultStatusCreated, resp.PaymentSource.Paypal.Attributes.Vault.Status)

	marshaled, err := json.Marshal(&resp)
	require.NoError(t, err)
	assert.JSONEq(t, raw, string(marshaled))
}

func TestOrderAndAuthorizeOrderResponsePaymentSource(t *testing.T) {
	// Covers GetOrder and single-step vaulted CreateOrder responses (both return *Order).
	orderRaw := `{
		"id": "8K832279M55989614",
		"status": "COMPLETED",
		"intent": "CAPTURE",
		"payment_source": {
			"paypal": {
				"email_address": "buyer@paypal.com",
				"account_id": "XQHSN372NGSP2",
				"account_status": "UNVERIFIED",
				"name": {
					"given_name": "Tom",
					"surname": "Business"
				},
				"phone_number": {
					"national_number": "8127081430"
				},
				"address": {
					"country_code": "US"
				},
				"stored_credential": {
					"payment_initiator": "MERCHANT",
					"charge_pattern": "RECURRING_PREPAID",
					"usage": "SUBSEQUENT"
				},
				"attributes": {
					"vault": {
						"id": "8kk8451t",
						"status": "VAULTED",
						"customer": {
							"id": "123456789"
						}
					}
				}
			}
		}
	}`

	var order Order
	require.NoError(t, json.Unmarshal([]byte(orderRaw), &order))
	require.NotNil(t, order.PaymentSource)
	require.NotNil(t, order.PaymentSource.Paypal)
	assert.Equal(t, "buyer@paypal.com", order.PaymentSource.Paypal.EmailAddress)
	assert.Equal(t, "XQHSN372NGSP2", order.PaymentSource.Paypal.AccountID)
	assert.Equal(t, "UNVERIFIED", order.PaymentSource.Paypal.AccountStatus)
	require.NotNil(t, order.PaymentSource.Paypal.PhoneNumber)
	assert.Equal(t, "8127081430", order.PaymentSource.Paypal.PhoneNumber.NationalNumber)
	require.NotNil(t, order.PaymentSource.Paypal.Address)
	assert.Equal(t, "US", order.PaymentSource.Paypal.Address.CountryCode)
	require.NotNil(t, order.PaymentSource.Paypal.StoredCredential)
	assert.Equal(t, "MERCHANT", order.PaymentSource.Paypal.StoredCredential.PaymentInitiator)
	assert.Equal(t, "RECURRING_PREPAID", order.PaymentSource.Paypal.StoredCredential.ChargePattern)
	assert.Equal(t, "SUBSEQUENT", order.PaymentSource.Paypal.StoredCredential.Usage)
	require.NotNil(t, order.PaymentSource.Paypal.Attributes)
	require.NotNil(t, order.PaymentSource.Paypal.Attributes.Vault)
	assert.Equal(t, "8kk8451t", order.PaymentSource.Paypal.Attributes.Vault.ID)
	assert.Equal(t, VaultStatusVaulted, order.PaymentSource.Paypal.Attributes.Vault.Status)
	require.NotNil(t, order.PaymentSource.Paypal.Attributes.Vault.Customer)
	assert.Equal(t, "123456789", order.PaymentSource.Paypal.Attributes.Vault.Customer.ID)

	orderMarshaled, err := json.Marshal(&order)
	require.NoError(t, err)
	assert.JSONEq(t, orderRaw, string(orderMarshaled))

	// Covers AuthorizeOrder responses (*AuthorizeOrderResponse).
	var authResp AuthorizeOrderResponse
	require.NoError(t, json.Unmarshal([]byte(orderRaw), &authResp))
	require.NotNil(t, authResp.PaymentSource)
	require.NotNil(t, authResp.PaymentSource.Paypal)
	assert.Equal(t, "buyer@paypal.com", authResp.PaymentSource.Paypal.EmailAddress)
	require.NotNil(t, authResp.PaymentSource.Paypal.Attributes)
	require.NotNil(t, authResp.PaymentSource.Paypal.Attributes.Vault)
	assert.Equal(t, "8kk8451t", authResp.PaymentSource.Paypal.Attributes.Vault.ID)

	authMarshaled, err := json.Marshal(&authResp)
	require.NoError(t, err)
	assert.JSONEq(t, orderRaw, string(authMarshaled))
}

func TestCreateOrderPaymentSourceRequestMarshalUntouched(t *testing.T) {
	usageType := "MERCHANT"
	vaultOnPurchase := PaymentSource{
		Paypal: &PaymentSourcePaypal{
			Attributes: &PaymentSourcePaypalAttributes{
				Vault: &PaymentSourcePaypalAttributesVault{
					StoreInVault: "ON_SUCCESS",
					UsageType:    &usageType,
				},
			},
			ExperienceContext: &PaymentSourcePaypalExperienceContext{
				PaymentMethodPreference: "IMMEDIATE_PAYMENT_REQUIRED",
				BrandName:               "Adapty",
				Locale:                  "en-US",
				LandingPage:             "LOGIN",
				ShippingPreference:      "NO_SHIPPING",
				UserAction:              "PAY_NOW",
				ReturnURL:               "https://example.com/return",
				CancelURL:               "https://example.com/cancel",
			},
		},
	}

	gotVaultReq, err := json.Marshal(&vaultOnPurchase)
	require.NoError(t, err)
	assert.JSONEq(t, `{
		"paypal": {
			"attributes": {
				"vault": {
					"store_in_vault": "ON_SUCCESS",
					"usage_type": "MERCHANT"
				}
			},
			"experience_context": {
				"payment_method_preference": "IMMEDIATE_PAYMENT_REQUIRED",
				"brand_name": "Adapty",
				"locale": "en-US",
				"landing_page": "LOGIN",
				"shipping_preference": "NO_SHIPPING",
				"user_action": "PAY_NOW",
				"return_url": "https://example.com/return",
				"cancel_url": "https://example.com/cancel"
			}
		}
	}`, string(gotVaultReq))

	vaultID := "8kk8451t"
	recurringCharge := PaymentSource{
		Paypal: &PaymentSourcePaypal{
			VaultID: &vaultID,
		},
	}
	gotRecurringReq, err := json.Marshal(&recurringCharge)
	require.NoError(t, err)
	assert.JSONEq(t, `{"paypal":{"vault_id":"8kk8451t"}}`, string(gotRecurringReq))

	// Also verify CreateOrderWithPaypalRequestID end-to-end: outgoing request body
	// preserves exact CreateOrder wire format and incoming Order decodes payment_source.
	var capturedBody []byte
	var capturedReqID string
	c, err := NewClient("client-id", "secret", APIBaseSandBox)
	require.NoError(t, err)
	c.SetAccessToken("static-token")
	c.SetHTTPClient(&http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			assert.Equal(t, http.MethodPost, req.Method)
			assert.Equal(t, "/v2/checkout/orders", req.URL.Path)
			capturedReqID = req.Header.Get("PayPal-Request-Id")
			var readErr error
			capturedBody, readErr = io.ReadAll(req.Body)
			assert.NoError(t, readErr)
			return &http.Response{
				StatusCode: http.StatusCreated,
				Header:     make(http.Header),
				Body: io.NopCloser(strings.NewReader(`{
					"id": "8K832279M55989614",
					"status": "COMPLETED",
					"intent": "CAPTURE",
					"payment_source": {
						"paypal": {
							"email_address": "buyer@example.com",
							"account_id": "QYR5Z8XDVJNXQ",
							"account_status": "VERIFIED"
						}
					}
				}`)),
				Request: req,
			}, nil
		}),
	})

	units := []PurchaseUnitRequest{
		{
			Amount: &PurchaseUnitAmount{
				Currency: "USD",
				Value:    "19.99",
			},
		},
	}
	order, err := c.CreateOrderWithPaypalRequestID(context.Background(), OrderIntentCapture, units, &recurringCharge, nil, "req-123")
	require.NoError(t, err)
	assert.Equal(t, "req-123", capturedReqID)
	assert.JSONEq(t, `{
		"intent": "CAPTURE",
		"payment_source": {
			"paypal": {
				"vault_id": "8kk8451t"
			}
		},
		"purchase_units": [
			{
				"amount": {
					"currency_code": "USD",
					"value": "19.99"
				}
			}
		]
	}`, string(capturedBody))
	require.NotNil(t, order.PaymentSource)
	require.NotNil(t, order.PaymentSource.Paypal)
	assert.Equal(t, "buyer@example.com", order.PaymentSource.Paypal.EmailAddress)
	assert.Equal(t, "QYR5Z8XDVJNXQ", order.PaymentSource.Paypal.AccountID)
	assert.Equal(t, "VERIFIED", order.PaymentSource.Paypal.AccountStatus)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestCaptureOrderClientPreferHeaderAndConcurrency(t *testing.T) {
	captureBody := `{
		"id": "5O190127TN364715T",
		"status": "COMPLETED",
		"payment_source": {
			"paypal": {
				"email_address": "buyer@example.com",
				"account_id": "QYR5Z8XDVJNXQ",
				"account_status": "VERIFIED",
				"attributes": {
					"vault": {
						"id": "8kk8451t",
						"status": "VAULTED",
						"customer": {
							"id": "123456789"
						}
					}
				}
			}
		}
	}`
	orderBody := `{
		"id": "5O190127TN364715T",
		"status": "COMPLETED",
		"payment_source": {
			"paypal": {
				"email_address": "buyer@example.com",
				"attributes": {
					"vault": {
						"id": "8kk8451t",
						"status": "VAULTED"
					}
				}
			}
		}
	}`

	c, err := NewClient("client-id", "secret", APIBaseSandBox)
	require.NoError(t, err)
	c.SetAccessToken("static-token")
	c.SetHTTPClient(&http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch {
			case req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/capture"):
				assert.Equal(t, "return=representation", req.Header.Get("Prefer"))
				return &http.Response{
					StatusCode: http.StatusCreated,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(captureBody)),
					Request:    req,
				}, nil
			case req.Method == http.MethodGet && strings.Contains(req.URL.Path, "/v2/checkout/orders/"):
				// CaptureOrder must not globally pollute subsequent requests with Prefer.
				assert.Empty(t, req.Header.Get("Prefer"))
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(orderBody)),
					Request:    req,
				}, nil
			default:
				t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`{}`)),
					Request:    req,
				}, nil
			}
		}),
	})

	const workers = 16
	var wg sync.WaitGroup
	wg.Add(workers * 2)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			resp, err := c.CaptureOrder(context.Background(), "5O190127TN364715T", CaptureOrderRequest{})
			if !assert.NoError(t, err) {
				return
			}
			if !assert.NotNil(t, resp.PaymentSource) ||
				!assert.NotNil(t, resp.PaymentSource.Paypal) ||
				!assert.NotNil(t, resp.PaymentSource.Paypal.Attributes) ||
				!assert.NotNil(t, resp.PaymentSource.Paypal.Attributes.Vault) {
				return
			}
			assert.Equal(t, "buyer@example.com", resp.PaymentSource.Paypal.EmailAddress)
			assert.Equal(t, "8kk8451t", resp.PaymentSource.Paypal.Attributes.Vault.ID)
			assert.Equal(t, VaultStatusVaulted, resp.PaymentSource.Paypal.Attributes.Vault.Status)
			if assert.NotNil(t, resp.PaymentSource.Paypal.Attributes.Vault.Customer) {
				assert.Equal(t, "123456789", resp.PaymentSource.Paypal.Attributes.Vault.Customer.ID)
			}
		}()
		// Interleave concurrent GetOrder calls while captures are in flight to verify
		// no transient or sticky Prefer header leakage.
		go func() {
			defer wg.Done()
			gotOrder, err := c.GetOrder(context.Background(), "5O190127TN364715T")
			if !assert.NoError(t, err) {
				return
			}
			assert.Equal(t, "5O190127TN364715T", gotOrder.ID)
			if assert.NotNil(t, gotOrder.PaymentSource) &&
				assert.NotNil(t, gotOrder.PaymentSource.Paypal) &&
				assert.NotNil(t, gotOrder.PaymentSource.Paypal.Attributes) &&
				assert.NotNil(t, gotOrder.PaymentSource.Paypal.Attributes.Vault) {
				assert.Equal(t, "8kk8451t", gotOrder.PaymentSource.Paypal.Attributes.Vault.ID)
			}
		}()
	}
	wg.Wait()

	gotOrder, err := c.GetOrder(context.Background(), "5O190127TN364715T")
	require.NoError(t, err)
	assert.Equal(t, "5O190127TN364715T", gotOrder.ID)
	require.NotNil(t, gotOrder.PaymentSource)
	require.NotNil(t, gotOrder.PaymentSource.Paypal)
	assert.Equal(t, "buyer@example.com", gotOrder.PaymentSource.Paypal.EmailAddress)
	require.NotNil(t, gotOrder.PaymentSource.Paypal.Attributes)
	require.NotNil(t, gotOrder.PaymentSource.Paypal.Attributes.Vault)
	assert.Equal(t, "8kk8451t", gotOrder.PaymentSource.Paypal.Attributes.Vault.ID)
}

func TestSetReturnRepresentationConcurrencyAndTokenRefreshNoDeadlock(t *testing.T) {
	var tokenHits atomic.Int32

	c, err := NewClient("client-id", "secret", APIBaseSandBox)
	require.NoError(t, err)
	c.SetHTTPClient(&http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if req.URL.Path == "/v1/oauth2/token" {
				tokenHits.Add(1)
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`{"access_token":"tok-1","token_type":"Bearer","expires_in":3600}`)),
					Request:    req,
				}, nil
			}
			assert.Equal(t, "Bearer tok-1", req.Header.Get("Authorization"))
			assert.Equal(t, "return=representation", req.Header.Get("Prefer"))
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(`{"id":"ORD-1","status":"COMPLETED"}`)),
				Request:    req,
			}, nil
		}),
	})

	// Explicit SetReturnRepresentation must be race-free and must not deadlock
	// when SendWithAuth refreshes the OAuth token while holding c.mu.
	c.SetReturnRepresentation()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		c.SetReturnRepresentation()
	}()
	go func() {
		defer wg.Done()
		order, err := c.GetOrder(context.Background(), "ORD-1")
		if assert.NoError(t, err) {
			assert.Equal(t, "ORD-1", order.ID)
		}
	}()
	wg.Wait()

	assert.Equal(t, int32(1), tokenHits.Load())
}
