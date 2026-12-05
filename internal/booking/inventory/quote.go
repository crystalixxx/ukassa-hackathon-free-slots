package inventory

// Quote is a snapshot. Amounts are totals for the entire party, in kopecks.
type Quote struct {
	OfferID      string `json:"offer_id"`
	Version      int    `json:"version"`
	SessionID    string `json:"session_id"`
	StartsAt     string `json:"starts_at"`
	Seats        int    `json:"seats"`
	TotalMinor   int64  `json:"total_minor"`
	DepositMinor int64  `json:"deposit_minor"`
	Currency     string `json:"currency"`
	ValidUntil   string `json:"valid_until"`
}
