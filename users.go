package akahu

import "context"

// UsersService retrieves the authenticated user's profile.
type UsersService service

func (s *UsersService) Get(ctx context.Context, token string) (*User, error) {
	return fetch[*User](ctx, s.api, request{path: "/me", token: token})
}

type User struct {
	ID              string `json:"_id"`
	Email           string `json:"email,omitempty"`
	PreferredName   string `json:"preferred_name,omitempty"`
	AccessGrantedAt string `json:"access_granted_at"`
	FirstName       string `json:"first_name,omitempty"`
	LastName        string `json:"last_name,omitempty"`
	Mobile          string `json:"mobile,omitempty"`
}

// PartiesService retrieves the parties associated with bank authorisations.
type PartiesService service

func (s *PartiesService) List(ctx context.Context, token string) ([]Party, error) {
	return fetch[[]Party](ctx, s.api, request{path: "/parties", token: token})
}

type Party struct {
	ID              string         `json:"_id"`
	AuthorisationID string         `json:"_authorisation"`
	ConnectionID    string         `json:"_connection"`
	UserID          string         `json:"_user"`
	Type            string         `json:"type"`
	Name            *PartyValue    `json:"name,omitempty"`
	DOB             *PartyValue    `json:"dob,omitempty"`
	TaxNumber       *PartyValue    `json:"tax_number,omitempty"`
	PhoneNumbers    []PartyContact `json:"phone_numbers,omitempty"`
	EmailAddresses  []PartyContact `json:"email_addresses,omitempty"`
	Addresses       []PartyAddress `json:"addresses,omitempty"`
}

type PartyValue struct {
	Value string `json:"value"`
}

type PartyContact struct {
	Subtype  string `json:"subtype"`
	Verified bool   `json:"verified"`
	Value    string `json:"value"`
}

type PartyAddress struct {
	Subtype    string `json:"subtype"`
	Value      string `json:"value"`
	Formatted  string `json:"formatted"`
	Components struct {
		Street     string `json:"street"`
		Suburb     string `json:"suburb"`
		City       string `json:"city"`
		Region     string `json:"region"`
		PostalCode string `json:"postal_code"`
		Country    string `json:"country"`
	} `json:"components"`
	GoogleMapsPlaceID string `json:"google_maps_place_id"`
}
