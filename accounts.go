package akahu

import (
	"context"
	"encoding/json"
	"net/url"
)

// AccountsService manages the user's connected accounts.
type AccountsService service

func (s *AccountsService) List(ctx context.Context, token string) ([]Account, error) {
	return fetch[[]Account](ctx, s.api, request{path: "/accounts", token: token})
}

func (s *AccountsService) Get(ctx context.Context, token, id string) (*Account, error) {
	return fetch[*Account](ctx, s.api, request{path: "/accounts/" + url.PathEscape(id), token: token})
}

// Revoke removes access to a single account.
func (s *AccountsService) Revoke(ctx context.Context, token, id string) error {
	return s.api.do(ctx, request{method: "DELETE", path: "/accounts/" + url.PathEscape(id), token: token}, nil)
}

// Refresh requests an asynchronous refresh of an account.
func (s *AccountsService) Refresh(ctx context.Context, token, id string) error {
	return refresh(ctx, s.api, token, id)
}

func refresh(ctx context.Context, a *api, token, id string) error {
	return a.do(ctx, request{method: "POST", path: "/refresh/" + url.PathEscape(id), token: token}, nil)
}

// RefreshAll requests a refresh of every connected account.
func (s *AccountsService) RefreshAll(ctx context.Context, token string) error {
	return s.api.do(ctx, request{method: "POST", path: "/refresh", token: token}, nil)
}

// AuthorisationsService manages access granted at a financial institution.
type AuthorisationsService service

// Revoke removes access to all accounts under the authorisation.
func (s *AuthorisationsService) Revoke(ctx context.Context, token, id string) error {
	return s.api.do(ctx, request{method: "DELETE", path: "/authorisations/" + url.PathEscape(id), token: token}, nil)
}

// ConnectionsService describes financial institutions and refreshes connections.
type ConnectionsService service

func (s *ConnectionsService) List(ctx context.Context) ([]Connection, error) {
	return fetch[[]Connection](ctx, s.api, request{path: "/connections", auth: basic})
}

func (s *ConnectionsService) Get(ctx context.Context, id string) (*Connection, error) {
	return fetch[*Connection](ctx, s.api, request{path: "/connections/" + url.PathEscape(id), auth: basic})
}

func (s *ConnectionsService) Refresh(ctx context.Context, token, id string) error {
	return refresh(ctx, s.api, token, id)
}

type ConnectionInfo struct {
	ID             string `json:"_id"`
	Name           string `json:"name"`
	Logo           string `json:"logo"`
	ConnectionType string `json:"connection_type"`
}

type Connection struct {
	ConnectionInfo
	ClassicID             string `json:"_classic,omitempty"`
	NewConnectionsEnabled bool   `json:"new_connections_enabled"`
	Mode                  string `json:"mode,omitempty"`
	Deadline              string `json:"deadline,omitempty"`
}

// AccountType identifies the kind of product held at the institution.
type AccountType string

const (
	AccountChecking    AccountType = "CHECKING"
	AccountSavings     AccountType = "SAVINGS"
	AccountCreditCard  AccountType = "CREDITCARD"
	AccountLoan        AccountType = "LOAN"
	AccountKiwiSaver   AccountType = "KIWISAVER"
	AccountInvestment  AccountType = "INVESTMENT"
	AccountTermDeposit AccountType = "TERMDEPOSIT"
	AccountForeign     AccountType = "FOREIGN"
	AccountTax         AccountType = "TAX"
	AccountRewards     AccountType = "REWARDS"
	AccountWallet      AccountType = "WALLET"
)

// AccountAttribute is a capability advertised by an account.
type AccountAttribute string

const (
	AttributePaymentTo    AccountAttribute = "PAYMENT_TO"
	AttributePaymentFrom  AccountAttribute = "PAYMENT_FROM"
	AttributeTransferTo   AccountAttribute = "TRANSFER_TO"
	AttributeTransferFrom AccountAttribute = "TRANSFER_FROM"
	AttributeTransactions AccountAttribute = "TRANSACTIONS"
)

// Account represents a connected financial account. Balance and other
// optional fields depend on the institution and access granted by the user.
type Account struct {
	ID               string                  `json:"_id"`
	MigratedID       string                  `json:"_migrated,omitempty"`
	AuthorisationID  string                  `json:"_authorisation"`
	CredentialsID    string                  `json:"_credentials,omitempty"`
	Connection       ConnectionInfo          `json:"connection"`
	Name             string                  `json:"name"`
	Status           string                  `json:"status"`
	FormattedAccount string                  `json:"formatted_account,omitempty"`
	Type             AccountType             `json:"type"`
	Attributes       []AccountAttribute      `json:"attributes"`
	Balance          *AccountBalance         `json:"balance,omitempty"`
	PaymentConsents  []AccountPaymentConsent `json:"payment_consents,omitempty"`
	Refreshed        *AccountRefreshState    `json:"refreshed,omitempty"`
	Meta             *AccountMeta            `json:"meta,omitempty"`
}

type AccountBalance struct {
	Currency  string      `json:"currency"`
	Current   json.Number `json:"current"`
	Available json.Number `json:"available,omitempty"`
	Limit     json.Number `json:"limit,omitempty"`
	Overdrawn *bool       `json:"overdrawn,omitempty"`
}

type AccountRefreshState struct {
	Balance      string `json:"balance,omitempty"`
	Meta         string `json:"meta,omitempty"`
	Transactions string `json:"transactions,omitempty"`
	Party        string `json:"party,omitempty"`
}

// AccountMeta retains institution-specific fields in Extra.
type AccountMeta struct {
	Holder      string                     `json:"holder,omitempty"`
	LoanDetails *AccountLoanDetails        `json:"loan_details,omitempty"`
	Extra       map[string]json.RawMessage `json:"-"`
}

func (m *AccountMeta) UnmarshalJSON(data []byte) error {
	type plain AccountMeta
	var meta plain
	if err := json.Unmarshal(data, &meta); err != nil {
		return err
	}
	if err := json.Unmarshal(data, &meta.Extra); err != nil {
		return err
	}
	delete(meta.Extra, "holder")
	delete(meta.Extra, "loan_details")
	*m = AccountMeta(meta)
	return nil
}

func (m AccountMeta) MarshalJSON() ([]byte, error) {
	fields := make(map[string]any, len(m.Extra)+2)
	for k, v := range m.Extra {
		fields[k] = v
	}
	if m.Holder != "" {
		fields["holder"] = m.Holder
	}
	if m.LoanDetails != nil {
		fields["loan_details"] = m.LoanDetails
	}
	return json.Marshal(fields)
}

type AccountLoanDetails struct {
	Purpose  string `json:"purpose"`
	Type     string `json:"type"`
	Interest struct {
		Rate      json.Number `json:"rate"`
		Type      string      `json:"type"`
		ExpiresAt string      `json:"expires_at,omitempty"`
	} `json:"interest"`
	IsInterestOnly        bool   `json:"is_interest_only"`
	InterestOnlyExpiresAt string `json:"interest_only_expires_at,omitempty"`
	Term                  *struct {
		Years  int `json:"years,omitempty"`
		Months int `json:"months,omitempty"`
	} `json:"term,omitempty"`
	MaturesAt        string      `json:"matures_at,omitempty"`
	InitialPrincipal json.Number `json:"initial_principal,omitempty"`
	Repayment        *struct {
		Frequency  string      `json:"frequency,omitempty"`
		NextDate   string      `json:"next_date,omitempty"`
		NextAmount json.Number `json:"next_amount"`
	} `json:"repayment,omitempty"`
}

type AccountPaymentConsent struct {
	SingleLimit   json.Number                 `json:"single_limit"`
	PeriodicLimit PaymentConsentPeriodicLimit `json:"periodic_limit"`
	Payees        []Payee                     `json:"payees"`
}

type PaymentConsentPeriodicLimit struct {
	Amount    json.Number `json:"amount"`
	Frequency string      `json:"frequency"`
}
