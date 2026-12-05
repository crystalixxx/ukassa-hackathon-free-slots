
import { useState } from 'react'

import {
  date,
  type Schedule as ScheduleData,
} from '../../../api/client'

import { Icon } from '../components/Icon'
import { ConfirmDialog } from '../components/ConfirmDialog'

interface ScheduleProps {
  schedule?: ScheduleData
  busy: boolean
  onCancel: (id: string) => Promise<boolean>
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

    const success = await onCancel(selected.id)

    if (success) {
      setSelected(null)
    } else {
      window.alert(
        'Не удалось отменить бронирование. Попробуйте ещё раз.',
      )
    }
  }

  const sessions = [...(schedule?.sessions ?? [])].sort(
    (a, b) =>
      new Date(a.starts_at).getTime() -
      new Date(b.starts_at).getTime(),
  )

  return (
    <div className="fs-page">
      <div className="fs-page-heading">
        <h1>Расписание</h1>
        <p>Управление занятиями и бронированиями</p>
      </div>

      {!schedule ? (
        <section className="fs-panel">
          <div className="fs-empty">
            <Icon name="calendar" size={28} />
            <strong>
              {busy
                ? 'Загрузка расписания…'
                : 'Данные расписания пока недоступны'}
            </strong>
          </div>
        </section>
      ) : sessions.length === 0 ? (
        <section className="fs-panel">
          <div className="fs-empty">
            <Icon name="calendar" size={28} />
            <strong>Нет запланированных занятий</strong>
            <p>
              Здесь будут отображаться занятия студии
            </p>
          </div>
        </section>
      ) : (
        <div className="fs-schedule-list">
          {sessions.map((session) => (
            <section
              className="fs-panel"
              key={session.session_id}
            >
              <div className="fs-panel-heading">
                <div>
                  <h2>{date(session.starts_at)}</h2>
                  <p>
                    Бронирований: {session.bookings.length}
                  </p>
                </div>

                <span
                  className={`fs-status ${
                    session.free_seats > 0
                      ? 'is-success'
                      : 'is-neutral'
                  }`}
                >
                  {session.free_seats > 0
                    ? `Свободных мест: ${session.free_seats}`
                    : 'Нет свободных мест'}
                </span>
              </div>

              {session.bookings.length === 0 ? (
                <div className="fs-empty">
                  <Icon name="bookings" size={24} />
                  <p>Нет активных бронирований</p>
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
                          <td>
                            {booking.booking_id}
                          </td>

                          <td>{booking.seats}</td>

                          <td>
                            <button
                              type="button"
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
      )}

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
