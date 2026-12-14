package akahu

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

// WebhooksService manages subscriptions, event history and signature verification.
type WebhooksService struct {
	api     *api
	cache   WebhookCacheConfig
	lock    chan struct{}
	current WebhookSigningKey
}

func (s *WebhooksService) List(ctx context.Context, token string) ([]Webhook, error) {
	return fetch[[]Webhook](ctx, s.api, request{path: "/webhooks", token: token})
}

// Subscribe returns the new subscription ID.
func (s *WebhooksService) Subscribe(ctx context.Context, token string, p WebhookCreateParams) (string, error) {
	return fetch[string](ctx, s.api, request{method: "POST", path: "/webhooks", token: token, body: p, key: p.IdempotencyKey})
}

func (s *WebhooksService) Unsubscribe(ctx context.Context, token, id string) error {
	return s.api.do(ctx, request{method: "DELETE", path: "/webhooks/" + url.PathEscape(id), token: token}, nil)
}

func (s *WebhooksService) ListEvents(ctx context.Context, q WebhookEventQuery) ([]WebhookEvent, error) {
	return fetch[[]WebhookEvent](ctx, s.api, request{path: "/webhook-events", auth: basic, query: params("status", string(q.Status), "start", q.Start, "end", q.End)})
}

// GetPublicKey retrieves a PEM-encoded signing key directly from the API.
func (s *WebhooksService) GetPublicKey(ctx context.Context, id string) (string, error) {
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil {
		return "", fmt.Errorf("%w: invalid signing key ID", ErrInvalidWebhook)
	}
	return fetch[string](ctx, s.api, request{path: "/keys/" + strconv.FormatUint(n, 10), auth: basic})
}

// ErrInvalidWebhook identifies invalid key IDs, signatures and signed payloads.
var ErrInvalidWebhook = errors.New("akahu: invalid webhook")

// ValidateWebhook authenticates the original body bytes before parsing JSON.
// Pass the X-Akahu-Signing-Key and X-Akahu-Signature headers in that order.
func (s *WebhooksService) ValidateWebhook(ctx context.Context, keyID, signature string, body []byte) (*WebhookPayload, error) {
	id, err := strconv.ParseUint(keyID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid signing key ID", ErrInvalidWebhook)
	}
	sig, err := base64.StdEncoding.DecodeString(signature)
	if err != nil || len(sig) == 0 {
		return nil, fmt.Errorf("%w: malformed signature", ErrInvalidWebhook)
	}
	key, err := s.signingKey(ctx, id)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(body)
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], sig); err != nil {
		return nil, fmt.Errorf("%w: signature verification failed", ErrInvalidWebhook)
	}
	var payload WebhookPayload
	if err := json.Unmarshal(body, &payload); err != nil || payload.WebhookType == "" || payload.WebhookCode == "" {
		return nil, fmt.Errorf("%w: malformed payload", ErrInvalidWebhook)
	}
	return &payload, nil
}

// WebhookSigningKey is the latest public signing key and its fetch time.
type WebhookSigningKey struct {
	ID            uint64    `json:"id"`
	PEM           string    `json:"key"`
	LastRefreshed time.Time `json:"lastRefreshed"`
}

// WebhookSigningKeyCache allows multiple clients to share a trusted cache.
// Load should return a zero value on a miss. Store should replace the prior
// key atomically and avoid overwriting a newer key with an older one.
type WebhookSigningKeyCache interface {
	Load(ctx context.Context, key string) (WebhookSigningKey, error)
	Store(ctx context.Context, key string, value WebhookSigningKey) error
}

// WebhookCacheConfig defaults to a per-client cache with a 12-hour lifetime.
type WebhookCacheConfig struct {
	Cache  WebhookSigningKeyCache
	Key    string
	MaxAge time.Duration
}

func newWebhooksService(a *api, cfg WebhookCacheConfig) *WebhooksService {
	if cfg.MaxAge == 0 {
		cfg.MaxAge = 12 * time.Hour
	}
	if cfg.Key == "" {
		cfg.Key = "akahu__webhook_key"
	}
	return &WebhooksService{api: a, cache: cfg, lock: make(chan struct{}, 1)}
}

func (s *WebhooksService) signingKey(ctx context.Context, id uint64) (*rsa.PublicKey, error) {
	// Serialize refreshes so concurrent requests cannot roll the cache back
	// during key rotation. A caller waiting on another fetch can still cancel.
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case s.lock <- struct{}{}:
		defer func() { <-s.lock }()
	}
	cached := s.current
	if cache := s.cache.Cache; cache != nil {
		shared, err := cache.Load(ctx, s.cache.Key)
		if err != nil {
			return nil, fmt.Errorf("akahu: load signing key: %w", err)
		}
		if shared.ID > cached.ID || (shared.ID == cached.ID && shared.LastRefreshed.After(cached.LastRefreshed)) {
			cached = shared
		}
	}
	if id < cached.ID {
		return nil, fmt.Errorf("%w: signing key has expired", ErrInvalidWebhook)
	}
	if age := time.Since(cached.LastRefreshed); id == cached.ID && age >= 0 && age < s.cache.MaxAge {
		if key, err := parseSigningKey(cached.PEM); err == nil {
			s.current = cached
			return key, nil
		}
	}
	raw, err := s.GetPublicKey(ctx, strconv.FormatUint(id, 10))
	if err != nil {
		return nil, err
	}
	key, err := parseSigningKey(raw)
	if err != nil {
		return nil, err
	}
	s.current = WebhookSigningKey{ID: id, PEM: raw, LastRefreshed: time.Now()}
	if cache := s.cache.Cache; cache != nil {
		if err := cache.Store(ctx, s.cache.Key, s.current); err != nil {
			return nil, fmt.Errorf("akahu: store signing key: %w", err)
		}
	}
	return key, nil
}

func parseSigningKey(raw string) (*rsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(raw))
	if block != nil {
		switch block.Type {
		case "RSA PUBLIC KEY":
			if key, err := x509.ParsePKCS1PublicKey(block.Bytes); err == nil {
				return key, nil
			}
		case "PUBLIC KEY":
			public, err := x509.ParsePKIXPublicKey(block.Bytes)
			if key, ok := public.(*rsa.PublicKey); err == nil && ok {
				return key, nil
			}
		}
	}
	return nil, errors.New("akahu: invalid RSA signing key")
}

type WebhookType string

const (
	WebhookToken       WebhookType = "TOKEN"
	WebhookAccount     WebhookType = "ACCOUNT"
	WebhookTransaction WebhookType = "TRANSACTION"
	WebhookTransfer    WebhookType = "TRANSFER"
	WebhookPayment     WebhookType = "PAYMENT"
)

type WebhookStatus string

const (
	WebhookSent   WebhookStatus = "SENT"
	WebhookFailed WebhookStatus = "FAILED"
	WebhookRetry  WebhookStatus = "RETRY"
)

type Webhook struct {
	ID           string      `json:"_id"`
	Type         WebhookType `json:"type"`
	State        string      `json:"state"`
	URL          string      `json:"url"`
	CreatedAt    string      `json:"created_at"`
	UpdatedAt    string      `json:"updated_at"`
	LastCalledAt string      `json:"last_called_at"`
}

type WebhookCreateParams struct {
	WebhookType    WebhookType `json:"webhook_type"`
	State          string      `json:"state,omitempty"`
	IdempotencyKey string      `json:"-"`
}

type WebhookEventQuery struct {
	Status     WebhookStatus
	Start, End string
}

type WebhookEvent struct {
	ID           string         `json:"_id"`
	HookID       string         `json:"_hook"`
	Status       WebhookStatus  `json:"status"`
	Payload      WebhookPayload `json:"payload"`
	CreatedAt    string         `json:"created_at"`
	UpdatedAt    string         `json:"updated_at"`
	LastFailedAt string         `json:"last_failed_at,omitempty"`
}

// WebhookPayload fields depend on WebhookType and WebhookCode.
type WebhookPayload struct {
	WebhookType         WebhookType   `json:"webhook_type"`
	WebhookCode         string        `json:"webhook_code"`
	State               string        `json:"state"`
	ItemID              string        `json:"item_id,omitempty"`
	UpdatedFields       []string      `json:"updated_fields,omitempty"`
	PreviousItemID      string        `json:"previous_item_id,omitempty"`
	NewItemID           string        `json:"new_item_id,omitempty"`
	NewTransactions     int           `json:"new_transactions,omitempty"`
	NewTransactionIDs   []string      `json:"new_transaction_ids,omitempty"`
	RemovedTransactions []string      `json:"removed_transactions,omitempty"`
	ReceivedAt          string        `json:"received_at,omitempty"`
	Status              PaymentStatus `json:"status,omitempty"`
	StatusCode          string        `json:"status_code,omitempty"`
	StatusText          string        `json:"status_text,omitempty"`
}
