package inventory

import (
	"context"
	"database/sql"
	"fmt"
	"time"
	_ "time/tzdata"

	"freeslot.local/app/internal/platform"
)

type scheduleAddition struct {
	Catalog catalog `json:"catalog"`
}

func (i Inventory) appendSchedule(ctx context.Context, tx *sql.Tx, a platform.Actor, _ string, input scheduleAddition) (any, error) {
	in := input.Catalog
	if err := in.validate(); err != nil {
		return nil, err
	}
	var zone string
	var now time.Time
	if err := tx.QueryRowContext(ctx, "SELECT timezone,statement_timestamp() FROM booking.inventory_studios WHERE id=$1", a.StudioID).Scan(&zone, &now); err != nil {
		return nil, err
	}
	var err error
	in.Sessions, err = expandSchedule(in.Sessions, zone)
	if err != nil {
		return nil, err
	}
	for _, s := range in.Sessions {
		if !s.StartsAt.After(now) {
			return nil, inputError("Для добавления занятия выберите будущую дату.")
		}
	}
	if err = writeCatalog(ctx, tx, a.StudioID, in, now, true); err != nil {
		return nil, err
	}
	return i.readProfile(ctx, tx, a.StudioID)
}

func expandSchedule(rows []initialSession, zone string) ([]initialSession, error) {
	location, err := time.LoadLocation(zone)
	if err != nil {
		return nil, err
	}
	const localLayout = "2006-01-02T15:04"
	result := make([]initialSession, 0, len(rows))
	for _, row := range rows {
		first := row.StartsAt.In(location)
		if row.StartsLocal != "" {
			first, err = time.ParseInLocation(localLayout, row.StartsLocal, location)
			if err != nil || first.Format(localLayout) != row.StartsLocal {
				return nil, inputError("Проверьте дату и местное время занятия.")
			}
		}
		row.StartsAt = first
		result = append(result, row)
		for week := 1; week < row.WeeklyCount; week++ {
			next := row
			next.StartsAt = first.AddDate(0, 0, 7*week)
			if next.StartsAt.Hour() != first.Hour() || next.StartsAt.Minute() != first.Minute() {
				return nil, inputError("В серии есть дата, когда выбранное время пропускается при переводе часов. Измените время или разбейте серию.")
			}
			// '~' cannot occur in a caller-supplied reference. Each occurrence
			// has its own inventory, and only the first has imported bookings.
			next.Ref = fmt.Sprintf("%s~%d", row.Ref, week+1)
			next.Bookings = nil
			result = append(result, next)
		}
	}
	return result, nil
}
