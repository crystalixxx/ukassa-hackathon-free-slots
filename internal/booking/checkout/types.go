package checkout

type AcceptRequest struct {
	CommandID       string `json:"command_id"`
	ExpectedVersion int    `json:"expected_version"`
}

type Invoice struct {
	BookingID   string `json:"booking_id"`
	State       string `json:"state"`
	InvoiceID   string `json:"invoice_id,omitempty"`
	URL         string `json:"url,omitempty"`
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
}

type BookingStatus struct {
	BookingID string   `json:"booking_id"`
	OfferID   string   `json:"offer_id"`
	Status    string   `json:"status"`
	Invoice   *Invoice `json:"invoice,omitempty"`
}
