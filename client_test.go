package akahu

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func reply(status int, body string) (*http.Response, error) {
	return &http.Response{StatusCode: status, Header: http.Header{"X-Request-Id": {"req_1"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func clientFor(t *testing.T, fn transportFunc) *Client {
	t.Helper()
	c, err := NewClient(Config{AppToken: "app_token_test", AppSecret: "secret", HTTPClient: &http.Client{Transport: fn}, Retries: 2})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestConfig(t *testing.T) {
	for _, cfg := range []Config{
		{}, {AppToken: "bad-secret-value"}, {AppToken: "app_token_x", BaseURL: "/bad"},
		{AppToken: "app_token_x", BaseURL: "https://example.org?query"},
		{AppToken: "app_token_x", Retries: -1},
	} {
		if _, err := NewClient(cfg); err == nil || strings.Contains(err.Error(), "bad-secret-value") {
			t.Errorf("unexpected error %v", err)
		}
	}
	headers := http.Header{"X-Custom": {"test"}, "authorization": {"ignored"}, "idempotency-key": {"ignored"}}
	hc := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "http://localhost:9000/test/me" || r.Header.Get("X-Custom") != "test" || r.Header.Get("Authorization") != "Bearer user" || r.Header.Get("Idempotency-Key") != "" {
			t.Errorf("unexpected request: %s %v", r.URL, r.Header)
		}
		return reply(200, `{"success":true,"item":{"_id":"u1","email":"user@example.org"}}`)
	})}
	c, err := NewClient(Config{AppToken: "app_token_test", Headers: headers, HTTPClient: hc, BaseURL: "http://localhost:9000/test/"})
	if err != nil {
		t.Fatal(err)
	}
	headers.Set("X-Custom", "changed")
	if hc.CheckRedirect != nil {
		t.Fatal("modified caller HTTP client")
	}
	ctx := context.Background()
	u, err := c.Users.Get(ctx, "user")
	if err != nil || u.ID != "u1" || u.Email != "user@example.org" {
		t.Fatalf("user %v, %v", u, err)
	}
	if _, err = c.Categories.List(ctx); !errors.Is(err, ErrAppSecretRequired) {
		t.Fatal(err)
	}
	if _, err = c.Auth.Exchange(ctx, "code", "app://redirect"); !errors.Is(err, ErrAppSecretRequired) {
		t.Fatal(err)
	}
	if _, err = c.Accounts.List(ctx, ""); err == nil {
		t.Fatal("accepted empty token")
	}
	for _, id := range []string{"", ".", ".."} {
		if err := c.Accounts.Revoke(ctx, "user", id); err == nil {
			t.Fatalf("accepted ID %q", id)
		}
	}
}

func TestAPIError(t *testing.T) {
	for _, tt := range []struct {
		status           int
		body, want, code string
	}{
		{400, `{"error":"invalid_grant","error_description":"Code expired"}`, "Code expired", "invalid_grant"},
		{200, `{"success":false,"message":"Not available"}`, "Not available", ""},
		{429, `{"message":"Quota exceeded"}`, "Quota exceeded", ""},
		{503, "<html>Unavailable</html>", "Service Unavailable", ""},
	} {
		calls := 0
		c := clientFor(t, func(*http.Request) (*http.Response, error) { calls++; return reply(tt.status, tt.body) })
		_, err := c.Users.Get(context.Background(), "user")
		var e *APIError
		if !errors.As(err, &e) || e.StatusCode != tt.status || e.Message != tt.want || e.OAuthCode != tt.code || string(e.Body) != tt.body || e.Header.Get("X-Request-Id") != "req_1" || calls != 1 {
			t.Fatalf("unexpected error for %d: %#v, calls %d", tt.status, err, calls)
		}
	}
}

func TestMalformedResponse(t *testing.T) {
	for _, body := range []string{`{"success":`, `{"success":true}`, `{"success":true,"item":null}`, `{"success":true,"item":42}`} {
		c := clientFor(t, func(*http.Request) (*http.Response, error) { return reply(200, body) })
		if _, err := c.Users.Get(context.Background(), "user"); err == nil {
			t.Errorf("accepted %q", body)
		}
	}
}

func TestRedirectBlocked(t *testing.T) {
	c := clientFor(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.akahu.io" {
			t.Fatal("followed redirect")
		}
		resp, _ := reply(307, "")
		resp.Header.Set("Location", "https://elsewhere.example")
		return resp, nil
	})
	_, err := c.Auth.Exchange(context.Background(), "code", "app://callback")
	var e *APIError
	if !errors.As(err, &e) || e.StatusCode != 307 {
		t.Fatal(err)
	}
}

var generatedKey = regexp.MustCompile("^[0-9a-f]{32}$")

func TestRetryIdempotency(t *testing.T) {
	var firstKey string
	calls := 0
	c := clientFor(t, func(r *http.Request) (*http.Response, error) {
		calls++
		key := r.Header.Get("Idempotency-Key")
		data, err := io.ReadAll(r.Body)
		if err != nil || string(data) != `{"from":"acc_1","to":"acc_2","amount":10.50}` {
			t.Fatalf("body %s, %v", data, err)
		}
		if calls == 1 {
			firstKey = key
			return nil, io.ErrUnexpectedEOF
		}
		if !generatedKey.MatchString(key) || (calls == 2 && key != firstKey) || (calls == 3 && key == firstKey) {
			t.Fatalf("unexpected key %q on call %d", key, calls)
		}
		return reply(200, `{"success":true,"item_id":"old","item":{"_id":"tx","status":"READY","amount":10.50}}`)
	})
	for i := 0; i < 2; i++ {
		tr, err := c.Transfers.Create(context.Background(), "user", TransferCreateParams{From: "acc_1", To: "acc_2", Amount: "10.50"})
		if err != nil || tr.ID != "tx" || tr.Status != StatusReady || tr.Amount != "10.50" {
			t.Fatalf("transfer %v, %v", tr, err)
		}
	}
	if calls != 3 {
		t.Fatalf("%d calls", calls)
	}
}

func TestCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	c := clientFor(t, func(r *http.Request) (*http.Response, error) {
		calls++
		cancel()
		return nil, r.Context().Err()
	})
	if _, err := c.Users.Get(ctx, "user"); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("error %v, calls %d", err, calls)
	}
}

func TestAuthorization(t *testing.T) {
	redirect := "https://app.example/redirect?x=1&y=2"
	c := clientFor(t, func(r *http.Request) (*http.Response, error) {
		if r.Method != "POST" || r.URL.Path != "/v1/token" || r.Header.Get("Authorization") != "" || !generatedKey.MatchString(r.Header.Get("Idempotency-Key")) {
			t.Fatalf("exchange: %v", r)
		}
		var data map[string]string
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(data, map[string]string{"code": "code", "client_id": "app_token_test", "client_secret": "secret", "redirect_uri": redirect, "grant_type": "authorization_code"}) {
			t.Fatal(data)
		}
		return reply(200, `{"success":true,"access_token":"access","scope":"ENDURING_CONSENT","token_type":"bearer"}`)
	})
	opts := AuthorizationOptions{RedirectURI: redirect, RedirectMode: "deep_link", State: "s &+", Connection: "conn", Email: "user+1@example.org"}
	raw, err := c.Auth.BuildAuthorizationURL(opts)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host != "oauth.akahu.nz" || u.Scheme != "https" || !reflect.DeepEqual(u.Query(), url.Values{
		"redirect_uri": {redirect}, "redirect_mode": {"deep_link"}, "state": {opts.State}, "connection": {"conn"}, "email": {opts.Email}, "scope": {"ENDURING_CONSENT"}, "response_type": {"code"}, "client_id": {"app_token_test"},
	}) {
		t.Fatalf("URL %q, %v", raw, err)
	}
	raw, err = c.Identities.BuildAuthorizationURL(AuthorizationOptions{RedirectURI: redirect})
	if err != nil || !strings.Contains(raw, "scope=ONEOFF") || strings.Contains(raw, "state=") {
		t.Fatalf("URL %q, %v", raw, err)
	}
	token, err := c.Auth.Exchange(context.Background(), "code", redirect)
	if err != nil || token.AccessToken != "access" || token.TokenType != "bearer" {
		t.Fatalf("token %v, %v", token, err)
	}
}

func TestTransportFailure(t *testing.T) {
	calls := 0
	c := clientFor(t, func(r *http.Request) (*http.Response, error) {
		calls++
		return nil, io.ErrUnexpectedEOF
	})
	_, err := c.Identities.Get(context.Background(), "private-code")
	if !errors.Is(err, io.ErrUnexpectedEOF) || strings.Contains(err.Error(), "private-code") || calls != 3 {
		t.Fatalf("got %v after %d calls", err, calls)
	}
}

func TestDefaultNoRetries(t *testing.T) {
	calls := 0
	c, err := NewClient(Config{
		AppToken: "app_token_test",
		HTTPClient: &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			return nil, io.EOF
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Accounts.List(context.Background(), "user"); !errors.Is(err, io.EOF) || calls != 1 {
		t.Fatalf("got %v after %d calls", err, calls)
	}
}

func TestInvalidPost(t *testing.T) {
	c := clientFor(t, func(*http.Request) (*http.Response, error) {
		t.Fatal("sent invalid request")
		return nil, io.EOF
	})
	for _, p := range []TransferCreateParams{
		{From: "a", To: "b", Amount: "not a number"},
		{From: "a", To: "b", Amount: "2", IdempotencyKey: " "},
	} {
		if _, err := c.Transfers.Create(context.Background(), "user", p); err == nil {
			t.Fatal("expected input error")
		}
	}
}
