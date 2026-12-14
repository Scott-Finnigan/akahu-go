package akahu

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"net/url"
)

// TransactionsService retrieves posted and pending transactions.
type TransactionsService service

// TransactionQuery uses ISO 8601 timestamps. Its zero value requests the first
// page over the API's default time range.
type TransactionQuery struct {
	Start, End string
	Cursor     string
}

// TransactionPage may be empty even when another page exists.
type TransactionPage struct {
	Items  []Transaction `json:"items"`
	Cursor struct {
		Next *string `json:"next"` // nil on the final page
	} `json:"cursor"`
}

func (a *api) transactions(ctx context.Context, token, path string, q TransactionQuery) (*TransactionPage, error) {
	return fetch[*TransactionPage](ctx, a, request{path: path, token: token, query: params("start", q.Start, "end", q.End, "cursor", q.Cursor)})
}

// List returns one page across all connected accounts.
func (s *TransactionsService) List(ctx context.Context, token string, q TransactionQuery) (*TransactionPage, error) {
	return s.api.transactions(ctx, token, "/transactions", q)
}

// ListTransactions returns one page for the selected account.
func (s *AccountsService) ListTransactions(ctx context.Context, token, id string, q TransactionQuery) (*TransactionPage, error) {
	return s.api.transactions(ctx, token, "/accounts/"+url.PathEscape(id)+"/transactions", q)
}

// All yields transactions lazily, stopping on the first error or when the caller breaks.
func (s *TransactionsService) All(ctx context.Context, token string, q TransactionQuery) iter.Seq2[Transaction, error] {
	return s.api.allTransactions(ctx, token, "/transactions", q)
}

// AllTransactions iterates over every matching transaction for one account.
func (s *AccountsService) AllTransactions(ctx context.Context, token, id string, q TransactionQuery) iter.Seq2[Transaction, error] {
	return s.api.allTransactions(ctx, token, "/accounts/"+url.PathEscape(id)+"/transactions", q)
}

func (a *api) allTransactions(ctx context.Context, token, path string, query TransactionQuery) iter.Seq2[Transaction, error] {
	return func(yield func(Transaction, error) bool) {
		q := query
		for {
			page, err := a.transactions(ctx, token, path, q)
			if err != nil {
				yield(Transaction{}, err)
				return
			}
			for _, tx := range page.Items {
				if !yield(tx, nil) {
					return
				}
			}
			if page.Cursor.Next == nil {
				return
			}
			next := *page.Cursor.Next
			if next == "" || next == q.Cursor {
				yield(Transaction{}, errors.New("akahu: transaction cursor did not advance"))
				return
			}
			q.Cursor = next
		}
	}
}

func (s *TransactionsService) ListPending(ctx context.Context, token string) ([]PendingTransaction, error) {
	return fetch[[]PendingTransaction](ctx, s.api, request{path: "/transactions/pending", token: token})
}

func (s *AccountsService) ListPendingTransactions(ctx context.Context, token, id string) ([]PendingTransaction, error) {
	return fetch[[]PendingTransaction](ctx, s.api, request{path: "/accounts/" + url.PathEscape(id) + "/transactions/pending", token: token})
}

func (s *TransactionsService) Get(ctx context.Context, token, id string) (*Transaction, error) {
	return fetch[*Transaction](ctx, s.api, request{path: "/transactions/" + url.PathEscape(id), token: token})
}

func (s *TransactionsService) GetMany(ctx context.Context, token string, ids []string) ([]Transaction, error) {
	return fetch[[]Transaction](ctx, s.api, request{method: "POST", path: "/transactions/ids", token: token, body: ids})
}

// CategoriesService retrieves transaction categories and their groups.
type CategoriesService service

func (s *CategoriesService) List(ctx context.Context) ([]Category, error) {
	return fetch[[]Category](ctx, s.api, request{path: "/categories", auth: basic})
}

func (s *CategoriesService) Get(ctx context.Context, id string) (*Category, error) {
	return fetch[*Category](ctx, s.api, request{path: "/categories/" + url.PathEscape(id), auth: basic})
}

type Category struct {
	ID     string                   `json:"_id"`
	Name   string                   `json:"name"`
	Groups map[string]CategoryGroup `json:"groups"`
}

type CategoryGroup struct {
	ID   string `json:"_id"`
	Name string `json:"name"`
}

// TransactionType describes a transaction as classified by Akahu.
type TransactionType string

const (
	TransactionCredit        TransactionType = "CREDIT"
	TransactionDebit         TransactionType = "DEBIT"
	TransactionPayment       TransactionType = "PAYMENT"
	TransactionTransfer      TransactionType = "TRANSFER"
	TransactionStandingOrder TransactionType = "STANDING ORDER"
	TransactionEFTPOS        TransactionType = "EFTPOS"
	TransactionInterest      TransactionType = "INTEREST"
	TransactionFee           TransactionType = "FEE"
	TransactionCreditCard    TransactionType = "CREDIT CARD"
	TransactionTax           TransactionType = "TAX"
	TransactionDirectDebit   TransactionType = "DIRECT DEBIT"
	TransactionDirectCredit  TransactionType = "DIRECT CREDIT"
	TransactionATM           TransactionType = "ATM"
	TransactionLoan          TransactionType = "LOAN"
)

// Transaction includes optional merchant, category and metadata enrichment.
type Transaction struct {
	ID                string           `json:"_id"`
	UserID            string           `json:"_user"`
	AccountID         string           `json:"_account"`
	ConnectionID      string           `json:"_connection"`
	MigratedID        string           `json:"_migrated,omitempty"`
	MigratedAccountID string           `json:"_migrated_account,omitempty"`
	CreatedAt         string           `json:"created_at"`
	UpdatedAt         string           `json:"updated_at"`
	Date              string           `json:"date"`
	Hash              string           `json:"hash"`
	Description       string           `json:"description"`
	Amount            json.Number      `json:"amount"`
	Balance           json.Number      `json:"balance,omitempty"`
	Type              TransactionType  `json:"type"`
	Merchant          *Merchant        `json:"merchant,omitempty"`
	Category          *Category        `json:"category,omitempty"`
	Meta              *TransactionMeta `json:"meta,omitempty"`
}

type PendingTransaction struct {
	UserID       string           `json:"_user"`
	AccountID    string           `json:"_account"`
	ConnectionID string           `json:"_connection"`
	UpdatedAt    string           `json:"updated_at"`
	Date         string           `json:"date"`
	Description  string           `json:"description"`
	Amount       json.Number      `json:"amount"`
	Type         TransactionType  `json:"type"`
	Meta         *TransactionMeta `json:"meta,omitempty"`
}

type Merchant struct {
	ID      string `json:"_id"`
	Name    string `json:"name"`
	Website string `json:"website,omitempty"`
}

type TransactionMeta struct {
	Particulars  string              `json:"particulars,omitempty"`
	Code         string              `json:"code,omitempty"`
	Reference    string              `json:"reference,omitempty"`
	OtherAccount string              `json:"other_account,omitempty"`
	Conversion   *CurrencyConversion `json:"conversion,omitempty"`
	Logo         string              `json:"logo,omitempty"`
	CardSuffix   string              `json:"card_suffix,omitempty"`
}

type CurrencyConversion struct {
	Rate     json.Number `json:"rate"`
	Amount   json.Number `json:"amount"`
	Currency string      `json:"currency"`
}
