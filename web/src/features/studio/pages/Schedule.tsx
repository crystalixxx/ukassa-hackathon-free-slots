
import { useState } from 'react'
import { date, type Schedule as ScheduleData } from '../../../api/client'
import { Icon } from '../components/Icon'
import { ConfirmDialog } from '../components/ConfirmDialog'

interface ScheduleProps {
  schedule?: ScheduleData
  busy: boolean
  onCancel: (id: string) => Promise<void>
}

interface SelectedBooking {
  id: string
  startsAt: string
  seats: number
}

export function Schedule({
  schedule,
  busy,
  onCancel,
}: ScheduleProps) {
  const [selected, setSelected] =
    useState<SelectedBooking | null>(null)

  async function confirmCancel() {
    if (!selected || busy) return

    await onCancel(selected.id)
    setSelected(null)
  }

  return (
    <div className="fs-page">
      <div className="fs-page-heading">
        <h1>Расписание</h1>
        <p>Управление занятиями и бронированиями</p>
      </div>

      <div className="fs-schedule-list">
        {!schedule && (
          <div className="fs-panel fs-empty">
            Данные расписания пока недоступны
          </div>
        )}

        {schedule?.sessions.length === 0 && (
          <div className="fs-panel fs-empty">
            <Icon name="calendar" size={30} />
            <strong>Занятий пока нет</strong>
          </div>
        )}

        {schedule?.sessions.map((session) => (
          <section
            className="fs-panel"
            key={session.session_id}
          >
            <div className="fs-panel-heading">
              <div>
                <h2>{date(session.starts_at)}</h2>
                <p>Время московское</p>
              </div>

              <span
                className={`fs-status ${
                  session.free_seats > 0
                    ? 'fs-status-success'
                    : 'fs-status-neutral'
                }`}
              >
                Свободно: {session.free_seats}
              </span>
            </div>

            {session.bookings.length === 0 ? (
              <div className="fs-empty">
                Нет активных бронирований
              </div>
            ) : (
              <div className="fs-table-wrapper">
                <table className="fs-table">
                  <thead>
                    <tr>
                      <th>Бронирование</th>
                      <th>Количество мест</th>
                      <th>Действие</th>
                    </tr>
                  </thead>

                  <tbody>
                    {session.bookings.map((booking) => (
                      <tr key={booking.booking_id}>
                        <td>{booking.booking_id}</td>
                        <td>{booking.seats}</td>
                        <td>
                          <button
                            className="fs-button fs-button-danger"
                            disabled={busy}
                            onClick={() =>
                              setSelected({
                                id: booking.booking_id,
                                startsAt: session.starts_at,
                                seats: booking.seats,
                              })
                            }
                          >
                            Отменить запись
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </section>
        ))}
      </div>

      {selected && (
        <ConfirmDialog
          bookingId={selected.id}
          sessionDate={date(selected.startsAt)}
          seats={selected.seats}
          busy={busy}
          onClose={() => setSelected(null)}
          onConfirm={confirmCancel}
        />
      )}
    </div>
  )
}
