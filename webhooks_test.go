package akahu

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type testCache struct {
	name string
	key  WebhookSigningKey
}

func (c *testCache) Load(_ context.Context, name string) (WebhookSigningKey, error) {
	if name != c.name {
		return WebhookSigningKey{}, nil
	}
	return c.key, nil
}

func (c *testCache) Store(_ context.Context, name string, key WebhookSigningKey) error {
	c.name, c.key = name, key
	return nil
}

func TestWebhookValidation(t *testing.T) {
	ctx := context.Background()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(`{ "webhook_type":"ACCOUNT", "webhook_code":"UPDATE", "item_id":"acc", "updated_fields":["balance"] }`)
	sign := func(data []byte) string {
		sum := sha256.Sum256(data)
		sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, sum[:])
		if err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(sig)
	}
	sig := sign(body)
	pkix, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	transport := func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		block := pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&priv.PublicKey)}
		if r.URL.Path == "/v1/keys/2" {
			block = pem.Block{Type: "PUBLIC KEY", Bytes: pkix}
		}
		raw, _ := json.Marshal(string(pem.EncodeToMemory(&block)))
		return reply(200, `{"success":true,"item":`+string(raw)+"}")
	}
	c := clientFor(t, transport)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			payload, err := c.Webhooks.ValidateWebhook(ctx, "1", sig, body)
			if err != nil || payload.ItemID != "acc" || payload.WebhookType != WebhookAccount || payload.UpdatedFields[0] != "balance" {
				t.Errorf("payload %v, err %v", payload, err)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("got %d fetches", calls.Load())
	}
	if _, err := c.Webhooks.ValidateWebhook(ctx, "2", sig, body); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		id, signature string
		body          []byte
	}{
		{"1", sig, body}, {"-1", sig, body}, {"", sig, body}, {"2", "", body}, {"2", "invalid!", body},
		{"2", sig, append([]byte(" "), body...)}, {"2", sign([]byte("{")), []byte("{")},
	} {
		if p, err := c.Webhooks.ValidateWebhook(ctx, tt.id, tt.signature, tt.body); p != nil || !errors.Is(err, ErrInvalidWebhook) {
			t.Fatalf("expected validation failure for key %q, got %v, %v", tt.id, p, err)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("got %d fetches", calls.Load())
	}

	cache := &testCache{}
	newClient := func() *Client {
		c, err := NewClient(Config{AppToken: "app_token_test", AppSecret: "secret", HTTPClient: &http.Client{Transport: transportFunc(transport)}, WebhookCache: WebhookCacheConfig{Cache: cache, Key: "myapp", MaxAge: time.Hour}})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	validate := func() {
		if _, err := newClient().Webhooks.ValidateWebhook(ctx, "2", sig, body); err != nil {
			t.Fatal(err)
		}
	}
	validate()
	validate()
	if cache.key.ID != 2 || cache.name != "myapp" || calls.Load() != 3 {
		t.Fatal("shared cache not used")
	}
	cache.key.LastRefreshed = time.Now().Add(-2 * time.Hour)
	validate()
	if calls.Load() != 4 || time.Since(cache.key.LastRefreshed) > time.Minute {
		t.Fatal("expired key not refreshed")
	}
}
