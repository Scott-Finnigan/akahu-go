package akahu

import (
	"context"
	"errors"
	"net/url"
)

// AuthService manages the OAuth authorization code flow.
type AuthService service

// AuthorizationOptions configures the browser redirect. Generate a fresh State
// for each flow and validate it in the callback before exchanging the code.
type AuthorizationOptions struct {
	RedirectURI  string
	State        string
	Email        string
	Connection   string
	RedirectMode string
	Scope        string
	ResponseType string
	// Endpoint overrides https://oauth.akahu.nz/ for testing.
	Endpoint string
}

type AuthorizationToken struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	Scope       string `json:"scope"`
}

// BuildAuthorizationURL defaults to enduring consent.
func (s *AuthService) BuildAuthorizationURL(opts AuthorizationOptions) (string, error) {
	return s.api.authorizationURL(opts, "ENDURING_CONSENT")
}

func (a *api) authorizationURL(opts AuthorizationOptions, scope string) (string, error) {
	if opts.RedirectURI == "" {
		return "", errors.New("akahu: redirect URI required")
	}
	if opts.Endpoint == "" {
		opts.Endpoint = "https://oauth.akahu.nz/"
	}
	if !validEndpoint(opts.Endpoint) {
		return "", errors.New("akahu: invalid authorization endpoint")
	}
	if opts.Scope == "" {
		opts.Scope = scope
	}
	if opts.ResponseType == "" {
		opts.ResponseType = "code"
	}
	q := params("response_type", opts.ResponseType, "scope", opts.Scope, "client_id", a.appToken,
		"redirect_uri", opts.RedirectURI, "redirect_mode", opts.RedirectMode, "state", opts.State,
		"connection", opts.Connection, "email", opts.Email)
	return opts.Endpoint + "?" + q.Encode(), nil
}

// Exchange redeems a code using the same redirect URI as the original request.
// The optional grant type defaults to authorization_code.
func (s *AuthService) Exchange(ctx context.Context, code, redirectURI string, grantType ...string) (*AuthorizationToken, error) {
	if code == "" || redirectURI == "" || len(grantType) > 1 {
		return nil, errors.New("akahu: expected code, redirect URI and at most one grant type")
	}
	grant := "authorization_code"
	if len(grantType) == 1 {
		grant = grantType[0]
	}
	data := map[string]string{"code": code, "redirect_uri": redirectURI, "grant_type": grant, "client_id": s.api.appToken, "client_secret": s.api.appSecret}
	return fetch[*AuthorizationToken](ctx, s.api, request{method: "POST", path: "/token", auth: exchange, body: data})
}

// Revoke revokes the supplied user access token.
func (s *AuthService) Revoke(ctx context.Context, token string) error {
	return s.api.do(ctx, request{method: "DELETE", path: "/token", token: token}, nil)
}

// IdentitiesService handles one-off identity verification.
type IdentitiesService service

// BuildAuthorizationURL defaults to the ONEOFF scope.
func (s *IdentitiesService) BuildAuthorizationURL(opts AuthorizationOptions) (string, error) {
	return s.api.authorizationURL(opts, "ONEOFF")
}

// Get retrieves the result using the one-off authorization code.
func (s *IdentitiesService) Get(ctx context.Context, code string) (*IdentityResult, error) {
	return fetch[*IdentityResult](ctx, s.api, request{path: "/identity/" + url.PathEscape(code), auth: basic})
}

// VerifyName compares a name with the identity sources returned by Akahu.
func (s *IdentitiesService) VerifyName(ctx context.Context, code string, name IdentityVerifyNameQuery) (*IdentityVerifyNameResult, error) {
	return fetch[*IdentityVerifyNameResult](ctx, s.api, request{method: "POST", path: "/identity/" + url.PathEscape(code) + "/verify/name", auth: basic, body: name})
}

type IdentityResult struct {
	ID         string           `json:"_id"`
	Status     string           `json:"status"`
	CreatedAt  string           `json:"created_at"`
	UpdatedAt  string           `json:"updated_at"`
	ExpiresAt  string           `json:"expires_at"`
	Source     map[string]any   `json:"source"`
	Errors     []string         `json:"errors,omitempty"`
	Identities []map[string]any `json:"identities,omitempty"`
	Addresses  []map[string]any `json:"addresses,omitempty"`
	Accounts   []map[string]any `json:"accounts,omitempty"`
}

type IdentityVerifyNameQuery struct {
	GivenName  string `json:"given_name,omitempty"`
	MiddleName string `json:"middle_name,omitempty"`
	FamilyName string `json:"family_name"`
}

type IdentityVerifyNameResult struct {
	Sources []NameVerificationSource `json:"sources"`
}

type NameVerificationSource struct {
	Type         string               `json:"type"`
	MatchResult  string               `json:"match_result"`
	Meta         NameVerificationMeta `json:"meta"`
	Verification struct {
		GivenName     bool `json:"given_name"`
		GivenInitial  bool `json:"given_initial"`
		MiddleName    bool `json:"middle_name"`
		MiddleInitial bool `json:"middle_initial"`
		FamilyName    bool `json:"family_name"`
	} `json:"verification"`
}

// NameVerificationMeta contains fields for either HOLDER_NAME or PARTY_NAME.
type NameVerificationMeta struct {
	Name          string      `json:"name,omitempty"`
	Holder        string      `json:"holder,omitempty"`
	AccountNumber string      `json:"account_number,omitempty"`
	Address       string      `json:"address,omitempty"`
	Bank          string      `json:"bank,omitempty"`
	Branch        *BankBranch `json:"branch,omitempty"`
	Type          string      `json:"type,omitempty"`
	Initials      []string    `json:"initials,omitempty"`
	GivenName     string      `json:"given_name,omitempty"`
	MiddleName    string      `json:"middle_name,omitempty"`
	FamilyName    string      `json:"family_name,omitempty"`
	FullName      string      `json:"full_name,omitempty"`
	Prefix        string      `json:"prefix,omitempty"`
	Gender        string      `json:"gender,omitempty"`
}

type BankBranch struct {
	ID          string `json:"_id"`
	Description string `json:"description"`
	Phone       string `json:"phone"`
	Address     struct {
		Line1    string `json:"line1"`
		Line2    string `json:"line2,omitempty"`
		Line3    string `json:"line3,omitempty"`
		City     string `json:"city"`
		Country  string `json:"country"`
		Postcode string `json:"postcode"`
	} `json:"address"`
}
