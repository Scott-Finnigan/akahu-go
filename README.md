# akahu-go

Package `akahu` provides a Go client for the [Akahu v1 API](https://developers.akahu.nz/reference).
It requires Go 1.23 or later and uses only the standard library.

## Installation

```sh
go get github.com/Scott-Finnigan/akahu-go
```

## Usage

Create a client with an app token and pass the user's access token to each
user-scoped call. Clients are safe for concurrent use.

This example lists the accounts a user has connected to the application.

```go
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/Scott-Finnigan/akahu-go"
)

func main() {
	client, err := akahu.NewClient(akahu.Config{
		AppToken: os.Getenv("AKAHU_APP_TOKEN"),
	})
	if err != nil {
		log.Fatal(err)
	}

	ctx := context.Background()
	token := os.Getenv("AKAHU_USER_TOKEN")
	accounts, err := client.Accounts.List(ctx, token)
	if err != nil {
		log.Fatal(err)
	}

	for _, account := range accounts {
		fmt.Println(account.Connection.Name, account.Name)
	}
}
```

The [accounts example](examples/accounts/main.go) reads the same environment
variables and sets a request deadline.

## Authentication

Set `Config.AppSecret` on the server for app-scoped requests and OAuth code
exchange. If the secret is missing, these calls return `akahu.ErrAppSecretRequired`.

For [OAuth 2.0](https://developers.akahu.nz/docs/authorizing-with-oauth2), use
`client.Auth.BuildAuthorizationURL` to start the flow. Generate a unique,
unpredictable `State` for each request and verify it in the callback before
calling `client.Auth.Exchange`. Use the same redirect URI for both calls.

## Pagination

`client.Transactions.All` fetches pages as needed. Breaking out of the loop
stops further requests. An empty `TransactionQuery` uses the API's default
date range.

```go
for tx, err := range client.Transactions.All(ctx, token, akahu.TransactionQuery{}) {
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(tx.Date, tx.Description, tx.Amount)
}
```

Use `client.Accounts.AllTransactions` to limit results to one account.

For manual pagination, call `client.Transactions.List`. Stop when
`page.Cursor.Next == nil`. Otherwise, set `query.Cursor = *page.Cursor.Next`
and request the next page, even if the current page is empty.

## Errors and retries

The client returns `*akahu.APIError` for unsuccessful HTTP responses and
responses with `success: false`. Use `errors.As` to inspect the status code
and message.

```go
var apiErr *akahu.APIError
if errors.As(err, &apiErr) {
	log.Printf("Akahu API error (%d): %s", apiErr.StatusCode, apiErr.Message)
}
```

The default HTTP client has a 30-second timeout per attempt. Set
`Config.HTTPClient` to supply a custom client. A context deadline limits the
total time across attempts.

Retries are disabled by default. Set `Config.Retries` to retry transient
network failures before a response arrives. The client never retries HTTP
error responses.

## Payments and transfers

Amounts use `json.Number` to preserve decimal precision. For example,
`Amount: "5.00"` encodes the amount as a JSON number.

The client generates an idempotency key for each POST request and reuses it
on automatic retries. To retry a payment or transfer across separate calls,
set `IdempotencyKey` to the same unique value for that operation and keep the
request parameters unchanged.

## Webhooks

Pass the signing key ID, signature, and unmodified request body to
`client.Webhooks.ValidateWebhook`. The method verifies the signature before
decoding the payload.

```go
func verifyWebhook(client *akahu.Client, r *http.Request, body []byte) (*akahu.WebhookPayload, error) {
	return client.Webhooks.ValidateWebhook(
		r.Context(),
		r.Header.Get("X-Akahu-Signing-Key"),
		r.Header.Get("X-Akahu-Signature"),
		body,
	)
}
```

Use `errors.Is(err, akahu.ErrInvalidWebhook)` to identify validation failures.
The client caches the latest signing key for 12 hours by default. To share
keys across clients, implement `akahu.WebhookSigningKeyCache` and set
`Config.WebhookCache.Cache`.

See [Akahu's webhook guide](https://developers.akahu.nz/docs/reference-webhooks)
for event types and payloads.
