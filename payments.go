package akahu

import (
	"context"
	"encoding/json"
	"net/url"
)

// DateRange filters by ISO 8601 timestamps. Leave either field empty to use
// the server default.
type DateRange struct {
	Start, End string
}

func (q DateRange) values() url.Values {
	return params("start", q.Start, "end", q.End)
}

// PaymentsService handles payments to external accounts, including IRD.
type PaymentsService service

func (s *PaymentsService) List(ctx context.Context, token string, q DateRange) ([]Payment, error) {
	return fetch[[]Payment](ctx, s.api, request{path: "/payments", token: token, query: q.values()})
}

func (s *PaymentsService) Get(ctx context.Context, token, id string) (*Payment, error) {
	return fetch[*Payment](ctx, s.api, request{path: "/payments/" + url.PathEscape(id), token: token})
}

// Create initiates a payment. Set IdempotencyKey to reuse the same key across calls.
func (s *PaymentsService) Create(ctx context.Context, token string, p PaymentCreateParams) (*Payment, error) {
	return fetch[*Payment](ctx, s.api, request{method: "POST", path: "/payments", token: token, body: p, key: p.IdempotencyKey})
}

// CreateToIRD initiates a tax payment to Inland Revenue.
func (s *PaymentsService) CreateToIRD(ctx context.Context, token string, p IRDPaymentCreateParams) (*Payment, error) {
	return fetch[*Payment](ctx, s.api, request{method: "POST", path: "/payments/ird", token: token, body: p, key: p.IdempotencyKey})
}

func (s *PaymentsService) Cancel(ctx context.Context, token, id string) error {
	return s.api.do(ctx, request{method: "PUT", path: "/payments/" + url.PathEscape(id), token: token}, nil)
}

// TransfersService handles transfers between a user's own accounts.
type TransfersService service

func (s *TransfersService) List(ctx context.Context, token string, q DateRange) ([]Transfer, error) {
	return fetch[[]Transfer](ctx, s.api, request{path: "/transfers", token: token, query: q.values()})
}

func (s *TransfersService) Get(ctx context.Context, token, id string) (*Transfer, error) {
	return fetch[*Transfer](ctx, s.api, request{path: "/transfers/" + url.PathEscape(id), token: token})
}

// Create initiates a transfer. Set IdempotencyKey to reuse the same key across calls.
func (s *TransfersService) Create(ctx context.Context, token string, p TransferCreateParams) (*Transfer, error) {
	return fetch[*Transfer](ctx, s.api, request{method: "POST", path: "/transfers", token: token, body: p, key: p.IdempotencyKey})
}

type Payee struct {
	Name          string `json:"name"`
	AccountNumber string `json:"account_number"`
}

type PaymentMeta struct {
	Source      *PaymentSource      `json:"source,omitempty"`
	Destination *PaymentDestination `json:"destination,omitempty"`
}

type PaymentSource struct {
	Code      string `json:"code,omitempty"`
	Reference string `json:"reference,omitempty"`
}

type PaymentDestination struct {
	Particulars string `json:"particulars,omitempty"`
	Code        string `json:"code,omitempty"`
	Reference   string `json:"reference,omitempty"`
}

type PaymentCreateParams struct {
	From           string       `json:"from"`
	Amount         json.Number  `json:"amount"`
	To             Payee        `json:"to"`
	Meta           *PaymentMeta `json:"meta,omitempty"`
	IdempotencyKey string       `json:"-"`
}

type IRDPaymentCreateParams struct {
	From           string         `json:"from"`
	Amount         json.Number    `json:"amount"`
	Meta           IRDPaymentMeta `json:"meta"`
	IdempotencyKey string         `json:"-"`
}

type IRDPaymentMeta struct {
	TaxNumber string `json:"tax_number"`
	TaxType   string `json:"tax_type"`
	TaxPeriod string `json:"tax_period,omitempty"`
}

type TransferCreateParams struct {
	From           string      `json:"from"`
	To             string      `json:"to"`
	Amount         json.Number `json:"amount"`
	IdempotencyKey string      `json:"-"`
}

// PaymentStatus is shared by payments and transfers.
type PaymentStatus string

const (
	StatusReady           PaymentStatus = "READY"
	StatusPendingApproval PaymentStatus = "PENDING_APPROVAL"
	StatusPaused          PaymentStatus = "PAUSED"
	StatusSent            PaymentStatus = "SENT"
	StatusDeclined        PaymentStatus = "DECLINED"
	StatusError           PaymentStatus = "ERROR"
	StatusCancelled       PaymentStatus = "CANCELLED"
)

type StatusChange struct {
	Status PaymentStatus `json:"status"`
	Time   string        `json:"time"`
	ETA    string        `json:"eta,omitempty"`
}

type Payment struct {
	ID           string         `json:"_id"`
	From         string         `json:"from"`
	To           Payee          `json:"to"`
	Amount       json.Number    `json:"amount"`
	Meta         PaymentMeta    `json:"meta"`
	SID          string         `json:"sid"`
	Status       PaymentStatus  `json:"status"`
	StatusCode   string         `json:"status_code,omitempty"`
	StatusText   string         `json:"status_text,omitempty"`
	ApprovalType string         `json:"approval_type,omitempty"`
	Final        bool           `json:"final"`
	Timeline     []StatusChange `json:"timeline"`
	CreatedAt    string         `json:"created_at"`
	UpdatedAt    string         `json:"updated_at"`
	ReceivedAt   string         `json:"received_at,omitempty"`
	TimeoutAt    string         `json:"timeout_at,omitempty"`
}

type Transfer struct {
	ID         string         `json:"_id"`
	From       string         `json:"from"`
	To         string         `json:"to"`
	Amount     json.Number    `json:"amount"`
	SID        string         `json:"sid"`
	Status     PaymentStatus  `json:"status"`
	StatusText string         `json:"status_text,omitempty"`
	Final      bool           `json:"final"`
	Timeline   []StatusChange `json:"timeline"`
	CreatedAt  string         `json:"created_at"`
	UpdatedAt  string         `json:"updated_at"`
}
