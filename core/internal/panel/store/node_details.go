package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/currency"
	"golang.org/x/text/language"
)

// NodeDetails is what an operator records about a node beyond its groups
// and profile: where it is, how much traffic it may move, how its traffic
// counts toward user quotas, and what it costs.
type NodeDetails struct {
	Country string // ISO 3166-1 alpha-2, upper case; "" = not set
	Region  string // free label such as a region or city

	TrafficCapBytes *int64  // bytes per cap period; nil = no cap
	TrafficAlertPct *int    // share of the cap that raises an alert; nil = none
	TrafficResetDay int     // day of month (UTC) the cap period starts, 1-28
	Multiplier      float64 // user bytes through the node count this many times

	Provider         string
	MonthlyCostCents *int64 // hundredths of Currency; nil = not set
	Currency         string // ISO 4217, upper case
	BillingDay       *int   // day of month the node renews, 1-28
	Notes            string
}

// Node detail bounds.
const (
	MinMultiplier   = 0.1
	MaxMultiplier   = 10
	MaxPeriodDay    = 28 // every month has the day
	maxLabelRunes   = 64
	maxNotesRunes   = 2000
	DefaultResetDay = 1
)

// DetailError is a node detail the store refuses. Code is the API error
// code for it.
type DetailError struct{ Code, Msg string }

func (e *DetailError) Error() string { return "panel store: " + e.Msg }

// Node detail validation errors.
var (
	ErrBadCountry    = &DetailError{"invalid_country", "country must be an ISO 3166-1 alpha-2 code"}
	ErrBadCurrency   = &DetailError{"invalid_currency", "currency must be an ISO 4217 code"}
	ErrBadMultiplier = &DetailError{"invalid_multiplier", fmt.Sprintf("multiplier must be between %g and %g", MinMultiplier, float64(MaxMultiplier))}
	ErrBadDay        = &DetailError{"invalid_day", "reset and billing days must be between 1 and 28"}
	ErrBadTraffic    = &DetailError{"invalid_traffic", "the cap must be positive and the alert between 1 and 100 percent"}
	ErrBadCost       = &DetailError{"invalid_cost", "a cost must not be negative and needs a currency"}
	ErrTextTooLong   = &DetailError{"text_too_long", "region and provider take 64 characters, notes 2000"}
)

// normalize upper-cases the codes, trims the labels and checks every field,
// returning the first DetailError.
func (d *NodeDetails) normalize() error {
	d.Country = strings.ToUpper(strings.TrimSpace(d.Country))
	d.Currency = strings.ToUpper(strings.TrimSpace(d.Currency))
	d.Region, d.Provider, d.Notes = strings.TrimSpace(d.Region), strings.TrimSpace(d.Provider), strings.TrimSpace(d.Notes)
	switch {
	case d.Country != "" && !ValidCountry(d.Country):
		return ErrBadCountry
	case d.Currency != "" && !ValidCurrency(d.Currency):
		return ErrBadCurrency
	case d.Multiplier < MinMultiplier || d.Multiplier > MaxMultiplier:
		return ErrBadMultiplier
	case d.TrafficResetDay < 1 || d.TrafficResetDay > MaxPeriodDay,
		d.BillingDay != nil && (*d.BillingDay < 1 || *d.BillingDay > MaxPeriodDay):
		return ErrBadDay
	case d.TrafficCapBytes != nil && *d.TrafficCapBytes <= 0,
		d.TrafficAlertPct != nil && (*d.TrafficAlertPct < 1 || *d.TrafficAlertPct > 100):
		return ErrBadTraffic
	case d.MonthlyCostCents != nil && (*d.MonthlyCostCents < 0 || d.Currency == ""):
		return ErrBadCost
	case utf8.RuneCountInString(d.Region) > maxLabelRunes, utf8.RuneCountInString(d.Provider) > maxLabelRunes,
		utf8.RuneCountInString(d.Notes) > maxNotesRunes:
		return ErrTextTooLong
	}
	return nil
}

// ValidCountry reports whether code is an ISO 3166-1 alpha-2 country code
// in upper case, by the CLDR region data in x/text. Groupings (EU),
// reserved codes (UN) and replaced aliases (UK for GB) are refused; XK
// (Kosovo) and a few withdrawn codes CLDR still knows are taken.
func ValidCountry(code string) bool {
	if len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
		return false
	}
	r, err := language.ParseRegion(code)
	return err == nil && r.IsCountry() && r.Canonicalize().String() == code && r.ISO3() != "ZZZ"
}

// ValidCurrency reports whether code is an ISO 4217 currency code in upper
// case.
func ValidCurrency(code string) bool {
	u, err := currency.ParseISO(code)
	return err == nil && u.String() == code
}

// nodeDetailCols are the detail columns, in the order detailScan reads.
const nodeDetailCols = `country, region, traffic_cap_bytes, traffic_alert_pct, traffic_reset_day, consumption_multiplier,
    cap_used, cap_period, provider, monthly_cost_cents, currency, billing_day, notes`

// detailScan receives the detail columns of one node row.
type detailScan struct {
	d                      NodeDetails
	capBytes, cost         sql.NullInt64
	alert, billing         sql.NullInt64
	capUsed, capPeriodUnix int64
}

func (s *detailScan) dest() []any {
	return []any{&s.d.Country, &s.d.Region, &s.capBytes, &s.alert, &s.d.TrafficResetDay, &s.d.Multiplier,
		&s.capUsed, &s.capPeriodUnix, &s.d.Provider, &s.cost, &s.d.Currency, &s.billing, &s.d.Notes}
}

func (s *detailScan) apply(n *Node) {
	d := s.d
	d.TrafficCapBytes, d.MonthlyCostCents = int64Ptr(s.capBytes), int64Ptr(s.cost)
	d.TrafficAlertPct, d.BillingDay = intOrNil(s.alert), intOrNil(s.billing)
	n.Details, n.CapUsed, n.CapPeriod = d, s.capUsed, s.capPeriodUnix
}

// SetNodeDetails replaces a node's details. An invalid field is a
// *DetailError and changes nothing; an unknown node is ErrNotFound. When
// the reset day changes, the bytes of the new cap period are recounted
// from the node's usage history.
func (s *Store) SetNodeDetails(ctx context.Context, id string, d NodeDetails, now time.Time) (Node, error) {
	if err := d.normalize(); err != nil {
		return Node{}, err
	}
	err := s.inTx(ctx, func(tx *sqlTx) error {
		var day int
		var period, used int64
		err := tx.QueryRowContext(ctx, `SELECT traffic_reset_day, cap_period, cap_used FROM nodes WHERE id = ?`, id).Scan(&day, &period, &used)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("panel store: read node details: %w", err)
		}
		if start := CapPeriodStart(d.TrafficResetDay, now).Unix(); day != d.TrafficResetDay || period != start {
			if used, err = nodeBytesSince(ctx, tx, id, start); err != nil {
				return err
			}
			period = start
		}
		_, err = tx.ExecContext(ctx, `UPDATE nodes SET country = ?, region = ?, traffic_cap_bytes = ?, traffic_alert_pct = ?,
    traffic_reset_day = ?, consumption_multiplier = ?, cap_used = ?, cap_period = ?, provider = ?,
    monthly_cost_cents = ?, currency = ?, billing_day = ?, notes = ? WHERE id = ?`,
			d.Country, d.Region, nullable(d.TrafficCapBytes), nullable(d.TrafficAlertPct), d.TrafficResetDay, d.Multiplier,
			used, period, d.Provider, nullable(d.MonthlyCostCents), d.Currency, nullable(d.BillingDay), d.Notes, id)
		if err != nil {
			return fmt.Errorf("panel store: set node details: %w", err)
		}
		return nil
	})
	if err != nil {
		return Node{}, err
	}
	return s.GetNode(ctx, id)
}

func int64Ptr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	return &v.Int64
}

// nullable turns a nil pointer into SQL NULL and any other into its value.
func nullable[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}
