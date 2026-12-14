package akahu

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"testing"
)

func TestResources(t *testing.T) {
	ctx := context.Background()
	const (
		item = `{"success":true,"item":{"_id":"id"}}`
		list = `{"success":true,"items":[]}`
		ok   = `{"success":true}`
		user = "Bearer user"
		app  = "Basic YXBwX3Rva2VuX3Rlc3Q6c2VjcmV0"
	)
	var route, auth, body, key, response string
	expect := func(want, authorization, data, idem, result string) {
		t.Helper()
		if route != "" {
			t.Fatalf("missing request to %s", route)
		}
		route, auth, body, key, response = want, authorization, data, idem, result
	}
	c := clientFor(t, func(r *http.Request) (*http.Response, error) {
		got := r.Method + " " + r.URL.RequestURI()
		if got != route {
			t.Fatalf("got %s, expected %s", got, route)
		}
		route = ""
		if r.Header.Get("Authorization") != auth || r.Header.Get("X-Akahu-Id") != "app_token_test" || r.Header.Get("X-Akahu-Sdk") != sdk || r.UserAgent() != sdk {
			t.Fatalf("%s: headers %v", got, r.Header)
		}
		if k := r.Header.Get("Idempotency-Key"); (key == "auto" && !generatedKey.MatchString(k)) || (key != "auto" && key != k) {
			t.Fatalf("%s: key %q", got, k)
		}
		data, err := io.ReadAll(r.Body)
		if err != nil || string(data) != body || (body != "" && r.Header.Get("Content-Type") != "application/json") {
			t.Fatalf("%s: body %q, expected %q, %v", got, data, body, err)
		}
		return reply(200, response)
	})
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	result := func(_ any, err error) { t.Helper(); check(err) }

	expect("DELETE /v1/token", user, "", "", ok)
	check(c.Auth.Revoke(ctx, "user"))
	expect("GET /v1/parties", user, "", "", list)
	result(c.Parties.List(ctx, "user"))
	expect("GET /v1/identity/code%3F1", app, "", "", item)
	result(c.Identities.Get(ctx, "code?1"))
	expect("POST /v1/identity/code/verify/name", app, `{"family_name":"Smith"}`, "auto", `{"success":true,"item":{"sources":[{"type":"PARTY_NAME","verification":{"family_name":true}}]}}`)
	match, err := c.Identities.VerifyName(ctx, "code", IdentityVerifyNameQuery{FamilyName: "Smith"})
	check(err)
	if !match.Sources[0].Verification.FamilyName {
		t.Fatal("missing match")
	}
	expect("GET /v1/connections", app, "", "", list)
	result(c.Connections.List(ctx))
	expect("GET /v1/connections/conn", app, "", "", item)
	result(c.Connections.Get(ctx, "conn"))
	expect("POST /v1/refresh/conn", user, "", "auto", ok)
	check(c.Connections.Refresh(ctx, "user", "conn"))
	expect("GET /v1/categories", app, "", "", list)
	result(c.Categories.List(ctx))
	expect("GET /v1/categories/cat", app, "", "", item)
	result(c.Categories.Get(ctx, "cat"))
	expect("GET /v1/accounts", user, "", "", `{"success":true,"items":[{"_id":"acc","_authorisation":"auth","balance":{"current":9007199254740993.01},"meta":{"holder":"Test","custom":true}}]}`)
	accounts, err := c.Accounts.List(ctx, "user")
	check(err)
	a := accounts[0]
	if a.ID != "acc" || a.AuthorisationID != "auth" || a.Balance.Current != "9007199254740993.01" || a.Meta.Holder != "Test" || string(a.Meta.Extra["custom"]) != "true" {
		t.Fatalf("%+v", a)
	}
	data, err := json.Marshal(a.Meta)
	check(err)
	if string(data) != `{"custom":true,"holder":"Test"}` {
		t.Fatalf("%s", data)
	}
	expect("GET /v1/accounts/acc", user, "", "", item)
	result(c.Accounts.Get(ctx, "user", "acc"))
	expect("DELETE /v1/accounts/acc", user, "", "", ok)
	check(c.Accounts.Revoke(ctx, "user", "acc"))
	expect("DELETE /v1/authorisations/auth", user, "", "", ok)
	check(c.Authorisations.Revoke(ctx, "user", "auth"))
	expect("POST /v1/refresh/acc", user, "", "auto", ok)
	check(c.Accounts.Refresh(ctx, "user", "acc"))
	expect("POST /v1/refresh", user, "", "auto", ok)
	check(c.Accounts.RefreshAll(ctx, "user"))

	expect("GET /v1/accounts/acc/transactions/pending", user, "", "", list)
	result(c.Accounts.ListPendingTransactions(ctx, "user", "acc"))
	expect("GET /v1/accounts/acc/transactions?cursor=x%2By", user, "", "", `{"success":true,"items":[],"cursor":{"next":null}}`)
	page, err := c.Accounts.ListTransactions(ctx, "user", "acc", TransactionQuery{Cursor: "x+y"})
	check(err)
	if page.Cursor.Next != nil {
		t.Fatal("unexpected cursor")
	}
	expect("GET /v1/transactions", user, "", "", `{"success":true,"items":[],"cursor":{"next":"more"}}`)
	page, err = c.Transactions.List(ctx, "user", TransactionQuery{})
	check(err)
	if *page.Cursor.Next != "more" {
		t.Fatal("unexpected cursor")
	}
	expect("GET /v1/transactions/pending", user, "", "", list)
	result(c.Transactions.ListPending(ctx, "user"))
	expect("GET /v1/transactions/tx", user, "", "", item)
	result(c.Transactions.Get(ctx, "user", "tx"))
	expect("POST /v1/transactions/ids", user, `["a","b"]`, "auto", list)
	result(c.Transactions.GetMany(ctx, "user", []string{"a", "b"}))

	expect("GET /v1/payments?end=b&start=a", user, "", "", list)
	result(c.Payments.List(ctx, "user", DateRange{Start: "a", End: "b"}))
	expect("GET /v1/payments/pay", user, "", "", item)
	result(c.Payments.Get(ctx, "user", "pay"))
	expect("POST /v1/payments", user, `{"from":"a","amount":1.25,"to":{"name":"Test","account_number":"123"},"meta":{"source":{"code":"ref"}}}`, "one", item)
	result(c.Payments.Create(ctx, "user", PaymentCreateParams{From: "a", Amount: "1.25", To: Payee{Name: "Test", AccountNumber: "123"}, Meta: &PaymentMeta{Source: &PaymentSource{Code: "ref"}}, IdempotencyKey: "one"}))
	expect("POST /v1/payments/ird", user, `{"from":"a","amount":2,"meta":{"tax_number":"123","tax_type":"GST"}}`, "two", item)
	result(c.Payments.CreateToIRD(ctx, "user", IRDPaymentCreateParams{From: "a", Amount: "2", Meta: IRDPaymentMeta{TaxNumber: "123", TaxType: "GST"}, IdempotencyKey: "two"}))
	expect("PUT /v1/payments/pay", user, "", "", ok)
	check(c.Payments.Cancel(ctx, "user", "pay"))
	expect("GET /v1/transfers?start=a", user, "", "", list)
	result(c.Transfers.List(ctx, "user", DateRange{Start: "a"}))
	expect("GET /v1/transfers/tr", user, "", "", item)
	result(c.Transfers.Get(ctx, "user", "tr"))
	expect("POST /v1/transfers", user, `{"from":"a","to":"b","amount":1}`, "three", item)
	result(c.Transfers.Create(ctx, "user", TransferCreateParams{From: "a", To: "b", Amount: "1", IdempotencyKey: "three"}))

	expect("GET /v1/webhooks", user, "", "", list)
	result(c.Webhooks.List(ctx, "user"))
	expect("POST /v1/webhooks", user, `{"webhook_type":"ACCOUNT","state":"abc"}`, "four", `{"success":true,"item_id":"hook"}`)
	id, err := c.Webhooks.Subscribe(ctx, "user", WebhookCreateParams{WebhookType: WebhookAccount, State: "abc", IdempotencyKey: "four"})
	check(err)
	if id != "hook" {
		t.Fatal(id)
	}
	expect("DELETE /v1/webhooks/hook", user, "", "", ok)
	check(c.Webhooks.Unsubscribe(ctx, "user", id))
	expect("GET /v1/webhook-events?end=b&start=a&status=FAILED", app, "", "", list)
	result(c.Webhooks.ListEvents(ctx, WebhookEventQuery{Start: "a", End: "b", Status: WebhookFailed}))
	expect("GET /v1/keys/42", app, "", "", `{"success":true,"item":"pem"}`)
	result(c.Webhooks.GetPublicKey(ctx, "42"))
	if route != "" {
		t.Fatalf("missing request to %s", route)
	}
}

func TestTransactionIterator(t *testing.T) {
	var paths []string
	c := clientFor(t, func(r *http.Request) (*http.Response, error) {
		paths = append(paths, r.URL.RequestURI())
		switch r.URL.Query().Get("cursor") {
		case "":
			return reply(200, `{"success":true,"items":[],"cursor":{"next":"a+"}}`)
		case "a+":
			return reply(200, `{"success":true,"items":[{"_id":"first","amount":-0.30}],"cursor":{"next":"b"}}`)
		default:
			return reply(200, `{"success":true,"items":[{"_id":"second"}],"cursor":{"next":null}}`)
		}
	})
	var ids []string
	for tx, err := range c.Transactions.All(context.Background(), "user", TransactionQuery{Start: "s"}) {
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, tx.ID)
	}
	if !reflect.DeepEqual(ids, []string{"first", "second"}) || !reflect.DeepEqual(paths, []string{"/v1/transactions?start=s", "/v1/transactions?cursor=a%2B&start=s", "/v1/transactions?cursor=b&start=s"}) {
		t.Fatal(ids, paths)
	}
	paths = nil
	for _, err := range c.Accounts.AllTransactions(context.Background(), "user", "acc", TransactionQuery{Cursor: "a+"}) {
		if err != nil {
			t.Fatal(err)
		}
		break
	}
	if len(paths) != 1 || paths[0] != "/v1/accounts/acc/transactions?cursor=a%2B" {
		t.Fatal(paths)
	}
}

func TestTransactionIteratorFailure(t *testing.T) {
	for _, tt := range []struct {
		name     string
		status   int
		response string
	}{
		{"interrupted", 503, `{"success":false,"message":"unavailable"}`},
		{"repeated cursor", 200, `{"success":true,"items":[],"cursor":{"next":"next"}}`},
		{"missing items", 200, `{"success":true,"cursor":{"next":null}}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			c := clientFor(t, func(*http.Request) (*http.Response, error) {
				calls++
				switch calls {
				case 1:
					return reply(200, `{"success":true,"items":[{"_id":"a"}],"cursor":{"next":"next"}}`)
				case 2:
					return reply(tt.status, tt.response)
				default:
					t.Fatal("unexpected request after error")
					return nil, io.EOF
				}
			})
			yielded := 0
			for tx, err := range c.Transactions.All(context.Background(), "user", TransactionQuery{}) {
				yielded++
				if yielded == 1 && (err != nil || tx.ID != "a") {
					t.Fatalf("first transaction: %v, %v", tx, err)
				}
				if yielded == 2 && err == nil {
					t.Fatal("missing error")
				}
			}
			if yielded != 2 || calls != 2 {
				t.Fatalf("%d results after %d calls", yielded, calls)
			}
		})
	}
}
