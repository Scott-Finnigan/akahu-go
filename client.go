// Package akahu provides a client for the Akahu v1 API.
//
// Construct a Client with NewClient and reuse it across requests. Pass the
// appropriate user's access token to each user-scoped operation. Amounts use
// json.Number to preserve the decimal representation sent over the wire.
package akahu

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

const sdk = "akahu-go/dev"

// Config holds application credentials and optional transport settings.
type Config struct {
	AppToken string
	// AppSecret is required for OAuth exchange and app-scoped resources.
	AppSecret string
	// BaseURL includes the version. It defaults to https://api.akahu.io/v1.
	BaseURL string
	// HTTPClient controls timeouts, transports and proxies. The default timeout
	// is 30 seconds per attempt. Redirects are always disabled.
	HTTPClient *http.Client
	Headers    http.Header
	// Retries adds attempts for transient transport failures. Defaults to zero.
	Retries      int
	WebhookCache WebhookCacheConfig
}

// Client groups Akahu services. A client can be shared by concurrent goroutines.
type Client struct {
	Auth           *AuthService
	Identities     *IdentitiesService
	Users          *UsersService
	Parties        *PartiesService
	Accounts       *AccountsService
	Authorisations *AuthorisationsService
	Connections    *ConnectionsService
	Categories     *CategoriesService
	Transactions   *TransactionsService
	Payments       *PaymentsService
	Transfers      *TransfersService
	Webhooks       *WebhooksService
}

type api struct {
	appToken, appSecret, baseURL string
	httpClient                   *http.Client
	headers                      http.Header
	retries                      int
}

type service struct{ api *api }

// NewClient checks the configuration without making a network request.
func NewClient(cfg Config) (*Client, error) {
	suffix, ok := strings.CutPrefix(cfg.AppToken, "app_token_")
	if !ok || suffix == "" || strings.ContainsAny(suffix, ": \t\r\n") {
		return nil, errors.New("akahu: expected an app token beginning with app_token_")
	}
	if cfg.Retries < 0 || cfg.WebhookCache.MaxAge < 0 {
		return nil, errors.New("akahu: retries and webhook cache age must be non-negative")
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://api.akahu.io/v1"
	}
	if !validEndpoint(cfg.BaseURL) {
		return nil, errors.New("akahu: invalid API base URL")
	}
	hc := http.Client{Timeout: 30 * time.Second}
	if cfg.HTTPClient != nil {
		hc = *cfg.HTTPClient
	}
	// Never forward credentials or replay POST bodies to a redirect target.
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	headers := make(http.Header)
	for name, values := range cfg.Headers {
		for _, value := range values {
			headers.Add(name, value)
		}
	}
	headers.Del("Authorization")
	headers.Del("Idempotency-Key")
	headers.Set("X-Akahu-Id", cfg.AppToken)
	headers.Set("X-Akahu-Sdk", sdk)
	headers.Set("User-Agent", sdk)
	headers.Set("Accept", "application/json")
	a := &api{
		appToken:   cfg.AppToken,
		appSecret:  cfg.AppSecret,
		baseURL:    strings.TrimRight(cfg.BaseURL, "/"),
		httpClient: &hc,
		headers:    headers,
		retries:    cfg.Retries,
	}
	return &Client{
		Auth:           &AuthService{a},
		Identities:     &IdentitiesService{a},
		Users:          &UsersService{a},
		Parties:        &PartiesService{a},
		Accounts:       &AccountsService{a},
		Authorisations: &AuthorisationsService{a},
		Connections:    &ConnectionsService{a},
		Categories:     &CategoriesService{a},
		Transactions:   &TransactionsService{a},
		Payments:       &PaymentsService{a},
		Transfers:      &TransfersService{a},
		Webhooks:       newWebhooksService(a, cfg.WebhookCache),
	}, nil
}

func validEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && !strings.ContainsAny(raw, "?#")
}

// ErrAppSecretRequired indicates that an app-scoped request needs Config.AppSecret.
var ErrAppSecretRequired = errors.New("akahu: app secret required")

type authMode int

const (
	bearer authMode = iota
	basic
	exchange
)

type request struct {
	method, path string
	auth         authMode
	token        string
	query        url.Values
	body         any
	key          string
}

func fetch[T any](ctx context.Context, a *api, r request) (T, error) {
	var result T
	if err := a.do(ctx, r, &result); err != nil {
		var zero T
		return zero, err
	}
	return result, nil
}

func (a *api) do(ctx context.Context, r request, out any) error {
	if path.Clean(r.path) != r.path {
		return errors.New("akahu: missing or invalid resource ID")
	}
	if r.auth == bearer && strings.TrimSpace(r.token) == "" {
		return errors.New("akahu: user token required")
	}
	if r.auth != bearer && a.appSecret == "" {
		return ErrAppSecretRequired
	}
	endpoint := a.baseURL + r.path
	if len(r.query) > 0 {
		endpoint += "?" + r.query.Encode()
	}
	var data []byte
	headers := a.headers.Clone()
	if r.body != nil {
		var err error
		data, err = json.Marshal(r.body)
		if err != nil {
			return fmt.Errorf("akahu: encode request: %w", err)
		}
		headers.Set("Content-Type", "application/json")
	}
	if r.method == http.MethodPost {
		if r.key == "" {
			var b [16]byte
			if _, err := rand.Read(b[:]); err != nil {
				return fmt.Errorf("akahu: generate idempotency key: %w", err)
			}
			r.key = hex.EncodeToString(b[:])
		}
		if strings.TrimSpace(r.key) != r.key || strings.ContainsAny(r.key, "\r\n") {
			return errors.New("akahu: invalid idempotency key")
		}
		headers.Set("Idempotency-Key", r.key)
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, r.method, endpoint, bytes.NewReader(data))
		if err != nil {
			return err
		}
		req.Header = headers.Clone()
		switch r.auth {
		case bearer:
			req.Header.Set("Authorization", "Bearer "+r.token)
		case basic:
			req.SetBasicAuth(a.appToken, a.appSecret)
		}
		resp, err := a.httpClient.Do(req)
		if err == nil {
			defer resp.Body.Close()
			return decodeResponse(resp, out)
		}
		if attempt >= a.retries || ctx.Err() != nil || !retryable(err) {
			// The URL can contain an identity authorization code.
			var urlErr *url.Error
			if errors.As(err, &urlErr) {
				err = urlErr.Err
			}
			return fmt.Errorf("akahu: %s request failed: %w", req.Method, err)
		}
	}
}

func retryable(err error) bool {
	var cert *tls.CertificateVerificationError
	var dns *net.DNSError
	if errors.As(err, &cert) || (errors.As(err, &dns) && dns.IsNotFound) {
		return false
	}
	var op *net.OpError
	var network net.Error
	return errors.As(err, &op) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		(errors.As(err, &network) && network.Timeout())
}

// APIError represents an unsuccessful HTTP status or an Akahu error envelope.
// Body may contain sensitive data. Use errors.As to inspect the fields.
type APIError struct {
	StatusCode int
	Message    string
	OAuthCode  string
	Header     http.Header
	Body       []byte
}

func (e *APIError) Error() string { return fmt.Sprintf("akahu: HTTP %d: %s", e.StatusCode, e.Message) }

func decodeResponse(resp *http.Response, out any) error {
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("akahu: read response: %w", err)
	}
	if resp.StatusCode == http.StatusNoContent && out == nil {
		return nil
	}
	var envelope struct {
		Success     bool            `json:"success"`
		Item        json.RawMessage `json:"item"`
		Items       json.RawMessage `json:"items"`
		ItemID      json.RawMessage `json:"item_id"`
		Cursor      json.RawMessage `json:"cursor"`
		AccessToken string          `json:"access_token"`
		Message     string          `json:"message"`
		Error       string          `json:"error"`
		Description string          `json:"error_description"`
	}
	err = json.Unmarshal(data, &envelope)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || (err == nil && !envelope.Success) {
		msg := envelope.Description
		if msg == "" {
			msg = envelope.Message
		}
		if msg == "" {
			msg = envelope.Error
		}
		if msg == "" && resp.StatusCode >= 200 && resp.StatusCode < 300 {
			msg = "API did not report success"
		}
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		return &APIError{StatusCode: resp.StatusCode, Message: msg, OAuthCode: envelope.Error, Header: resp.Header, Body: data}
	}
	if err != nil {
		return fmt.Errorf("akahu: decode response: %w", err)
	}
	if out == nil {
		return nil
	}
	var payload []byte
	switch {
	case envelope.AccessToken != "":
		payload = data
	case envelope.Cursor != nil:
		if len(envelope.Items) == 0 || bytes.Equal(envelope.Items, []byte("null")) {
			return errors.New("akahu: missing page items")
		}
		payload = data
	case envelope.Item != nil && string(envelope.Item) != "null":
		payload = envelope.Item
	case envelope.ItemID != nil:
		payload = envelope.ItemID
	case envelope.Items != nil:
		payload = envelope.Items
	}
	if len(payload) == 0 || string(payload) == "null" {
		return errors.New("akahu: missing response payload")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	if err := decoder.Decode(out); err != nil {
		return fmt.Errorf("akahu: decode payload: %w", err)
	}
	return nil
}

func params(pairs ...string) url.Values {
	q := url.Values{}
	for i := 0; i < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			q.Set(pairs[i], pairs[i+1])
		}
	}
	return q
}
