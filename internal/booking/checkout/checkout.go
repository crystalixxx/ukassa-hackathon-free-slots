package checkout

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"freeslot.local/app/internal/platform"
)

type Checkout struct {
	db        *sql.DB
	inventory InventoryPort
}

func New(db *sql.DB, inventory InventoryPort) *Checkout {
	return &Checkout{db: db, inventory: inventory}
}

type Results struct {
	Seats    int    `json:"rebooked_seats"`
	Bookings int    `json:"confirmed_bookings"`
	Value    int64  `json:"booking_value_minor"`
	Deposits int64  `json:"received_deposits_minor"`
	Currency string `json:"currency"`
}

func (c Checkout) Results(ctx context.Context, studio string) (Results, error) {
	r := Results{Currency: "RUB"}
	err := c.db.QueryRowContext(ctx, `SELECT COALESCE(sum(seats),0),count(*),COALESCE(sum(total_minor),0),COALESCE(sum(received_deposit_minor),0)
 FROM booking.orders WHERE studio_id=$1 AND status='CONFIRMED'`, studio).Scan(&r.Seats, &r.Bookings, &r.Value, &r.Deposits)
	return r, err
}
func (c Checkout) Register(mux *http.ServeMux) {
	guests := platform.DatabaseSessions(c.db, platform.GuestRole)
	mux.HandleFunc("GET /guest/bookings/{id}", platform.WithSession(platform.GuestRole, guests, c.status))
	mux.HandleFunc("POST /guest/offers/{id}/accept", platform.WithSession(platform.GuestRole, guests, c.accept))
	for _, route := range []string{"POST /internal/tools/issue_deposit_invoice", "POST /internal/tools/check_deposit_invoice"} {
		mux.HandleFunc(route, platform.Authorized(platform.ServiceToken(), platform.Pending))
	}
}
func (c Checkout) status(w http.ResponseWriter, r *http.Request, a platform.Actor) {
	var b BookingStatus
	err := c.db.QueryRowContext(r.Context(), "SELECT id,offer_id,status FROM booking.orders WHERE id=$1 AND studio_id=$2 AND guest_id=$3", r.PathValue("id"), a.StudioID, a.GuestID).Scan(&b.BookingID, &b.OfferID, &b.Status)
	if errors.Is(err, sql.ErrNoRows) {
		platform.Error(w, 404, "not_found", "Бронь не найдена.")
		return
	}
	if err != nil {
		platform.DBError(w, err)
		return
	}
	platform.JSON(w, 200, b)
}
