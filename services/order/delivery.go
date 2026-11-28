package order

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Address is where an order ships. Field names follow common checkout forms.
type Address struct {
	FirstName   string `json:"firstName"`
	LastName    string `json:"lastName"`
	Company     string `json:"company,omitempty"`
	Street1     string `json:"street1"`
	Street2     string `json:"street2,omitempty"`
	City        string `json:"city"`
	PostalCode  string `json:"postalCode"`
	CountryArea string `json:"countryArea,omitempty"` // state / province
	Country     string `json:"country"`               // ISO 3166-1 alpha-2, e.g. "US"
	Phone       string `json:"phone,omitempty"`
}

// Delivery is what the shopper chose at checkout.
type Delivery struct {
	Email    string
	Address  Address
	MethodID string
}

// ShippingMethod is a way to ship an order. Prices live here, in the order
// service, because the order service is what charges them.
type ShippingMethod struct {
	ID            string
	Name          string
	PriceCents    int64
	FreeOverCents int64 // 0 = never free
	MinDays       int32
	MaxDays       int32
}

var shippingMethods = []ShippingMethod{
	{ID: "standard", Name: "Standard", PriceCents: 500, FreeOverCents: 7500, MinDays: 3, MaxDays: 5},
	{ID: "express", Name: "Express", PriceCents: 1500, MinDays: 1, MaxDays: 2},
}

// ShippingMethods lists the methods in display order.
func ShippingMethods() []ShippingMethod {
	out := make([]ShippingMethod, len(shippingMethods))
	copy(out, shippingMethods)
	return out
}

// ShippingCents prices a method for an order subtotal.
func ShippingCents(methodID string, subtotalCents int64) (int64, error) {
	for _, m := range shippingMethods {
		if m.ID == methodID {
			if m.FreeOverCents > 0 && subtotalCents >= m.FreeOverCents {
				return 0, nil
			}
			return m.PriceCents, nil
		}
	}
	return 0, invalid("unknown delivery method %q", methodID)
}

var (
	countryPattern = regexp.MustCompile(`^[A-Z]{2}$`)
	emailPattern   = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
)

// Normalize trims every field, upper-cases the country and checks lengths.
func (a Address) Normalize() (Address, error) {
	trim := strings.TrimSpace
	a = Address{
		FirstName: trim(a.FirstName), LastName: trim(a.LastName), Company: trim(a.Company),
		Street1: trim(a.Street1), Street2: trim(a.Street2), City: trim(a.City),
		PostalCode: trim(a.PostalCode), CountryArea: trim(a.CountryArea),
		Country: strings.ToUpper(trim(a.Country)), Phone: trim(a.Phone),
	}
	required := map[string]string{
		"first name": a.FirstName, "last name": a.LastName, "street address": a.Street1,
		"city": a.City, "postal code": a.PostalCode,
	}
	for name, value := range required {
		if value == "" {
			return Address{}, invalid("%s is required", name)
		}
	}
	for _, value := range []string{a.FirstName, a.LastName, a.Company, a.Street1, a.Street2, a.City, a.PostalCode, a.CountryArea, a.Phone} {
		if utf8.RuneCountInString(value) > 128 {
			return Address{}, invalid("address fields must be at most 128 characters")
		}
	}
	if !countryPattern.MatchString(a.Country) {
		return Address{}, invalid("country must be a two-letter code")
	}
	return a, nil
}

func (d Delivery) validate() (Delivery, error) {
	d.Email = strings.ToLower(strings.TrimSpace(d.Email))
	if len(d.Email) > 254 || !emailPattern.MatchString(d.Email) {
		return d, invalid("a valid email is required")
	}
	addr, err := d.Address.Normalize()
	if err != nil {
		return d, err
	}
	d.Address = addr
	if _, err := ShippingCents(d.MethodID, 0); err != nil {
		return d, err
	}
	return d, nil
}

func (m ShippingMethod) String() string {
	return fmt.Sprintf("%s (%d-%d days)", m.Name, m.MinDays, m.MaxDays)
}
