package platform

import (
 "context"
 "database/sql"
 "fmt"
 "net/http"
 "strings"
 "sync"
 "time"
)

type observation struct { count uint64; seconds float64 }
var metricMu sync.Mutex
var observations = map[string]observation{}

// Observe records completed operations, not unique business transactions.
func Observe(operation string, started time.Time, err error) {
 outcome := "success"
 if err != nil { outcome = "error" }
 key := fmt.Sprintf("operation=%q,outcome=%q", operation, outcome)
 metricMu.Lock()
 v := observations[key]
 v.count++
 v.seconds += time.Since(started).Seconds()
 observations[key] = v
 metricMu.Unlock()
}

func Metrics(db *sql.DB, business bool) http.HandlerFunc {
 return func(w http.ResponseWriter, r *http.Request) {
  var b strings.Builder
  b.WriteString("# TYPE freeslot_operation_total counter\n# TYPE freeslot_operation_duration_seconds_sum counter\n")
  metricMu.Lock()
  for k,v := range observations {
   fmt.Fprintf(&b,"freeslot_operation_total{%s} %d\nfreeslot_operation_duration_seconds_sum{%s} %g\n",k,v.count,k,v.seconds)
  }
  metricMu.Unlock()
  if business {
   ctx,cancel := context.WithTimeout(r.Context(), 3*time.Second)
   defer cancel()
   var published,free,held,offers,waiting,bookings,seats,value,deposits,paid,reviews int64
   err := db.QueryRowContext(ctx,`SELECT
    (SELECT COALESCE(sum(published_seats),0) FROM booking.sessions),
    (SELECT COALESCE(sum(free),0) FROM booking.inventory_availability),
    (SELECT COALESCE(sum(seats),0) FROM booking.offers WHERE status='held'),
    (SELECT count(*) FROM booking.offers),
    (SELECT count(*) FROM booking.wait_requests r WHERE left_at IS NULL AND NOT EXISTS (SELECT 1 FROM booking.offers o WHERE o.request_id=r.id AND o.status='confirmed')),
    (SELECT count(*) FROM booking.orders WHERE status='CONFIRMED'),
    (SELECT COALESCE(sum(seats),0) FROM booking.orders WHERE status='CONFIRMED'),
    (SELECT COALESCE(sum(total_minor),0) FROM booking.orders WHERE status='CONFIRMED'),
    (SELECT COALESCE(sum(received_deposit_minor),0) FROM booking.orders WHERE status='CONFIRMED'),
    (SELECT count(*) FROM booking.checkout_invoices WHERE status='PAID'),
    (SELECT count(*) FROM booking.checkout_invoices WHERE status='REVIEW')`).Scan(&published,&free,&held,&offers,&waiting,&bookings,&seats,&value,&deposits,&paid,&reviews)
   if err != nil { http.Error(w,"metrics query failed",http.StatusServiceUnavailable); return }
   for _,m := range []struct{name string; value float64}{
    {"published_seats",float64(published)},{"free_seats",float64(free)},{"held_seats",float64(held)},
    {"offers",float64(offers)},{"waiting_requests",float64(waiting)},{"confirmed_bookings",float64(bookings)},
    {"rebooked_seats",float64(seats)},{"booking_value_rubles",float64(value)/100},
    {"received_deposits_rubles",float64(deposits)/100},{"paid_invoices",float64(paid)},{"invoice_reviews",float64(reviews)},
   } { fmt.Fprintf(&b,"# TYPE freeslot_%s gauge\nfreeslot_%s %g\n",m.name,m.name,m.value) }
  }
  w.Header().Set("Content-Type","text/plain; version=0.0.4; charset=utf-8")
  fmt.Fprint(w,b.String())
 }
}
