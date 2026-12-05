
import { useState } from 'react'

import {
  date, money, type PaymentReview,
  type Schedule as ScheduleData,
} from '../../../api/client'

import { Icon } from '../components/Icon'
import { PaymentReviews } from '../components/PaymentReviews'
import { SessionQuota } from '../components/SessionQuota'
import { ConfirmDialog } from '../components/ConfirmDialog'

interface ScheduleProps {
  reviews: PaymentReview[]
  acceptsDeposits?: boolean
  timezone?: string
  schedule?: ScheduleData
  busy: boolean
  mutate: (run: () => Promise<unknown>) => Promise<void>
  onCancel: (id: string) => Promise<boolean>
}

interface SelectedBooking {
  id: string
  manual: boolean
  startsAt: string
  seats: number
}

export function Schedule({
  reviews,
  acceptsDeposits,
  timezone,
  schedule,
  busy,
  onCancel,
  mutate,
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

      <PaymentReviews reviews={reviews} schedule={schedule} timezone={timezone} busy={busy} mutate={mutate} />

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
          {sessions.map(({ reservations = [], ...session }) => (
            <section
              className="fs-panel"
              key={session.session_id}
            >
              <div className="fs-panel-heading">
                <div>
                  <h2>{session.service_name || 'Занятие'}</h2>
                  <p>{date(session.starts_at, timezone)}</p>
                  {session.service_name && <p>{money(session.price_per_seat_minor)} за место ·
                    {' '}{session.deposit_per_seat_minor ? `предоплата ${money(session.deposit_per_seat_minor)}` : 'без предоплаты'}</p>}
                  <p>Передано FreeSlot: {session.published_seats} · Можно выставить ещё: {session.publishable_seats}</p>
                </div>

                <span
                  className={`fs-status ${
                    session.free_seats > 0
                      ? 'is-success'
                      : 'is-neutral'
                  }`}
                >
                  {session.free_seats > 0
                    ? `Свободно в FreeSlot: ${session.free_seats}`
                    : 'Свободно в FreeSlot: 0'}
                </span>
              </div>

              {acceptsDeposits === false && session.deposit_per_seat_minor > 0 && Date.parse(session.starts_at) > Date.now() && (
                <p className="fs-payment-notice">Для предложений в чате подключите приём предоплаты. Сейчас доступна ручная запись.</p>
              )}
              {session.service_name && (
                <SessionQuota session={session} busy={busy} mutate={mutate} />
              )}
              {session.bookings.length === 0 && reservations.length === 0 ? (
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
                        <th>Статус или действие</th>
                      </tr>
                    </thead>

                    <tbody>
                      {session.bookings.map((booking) => (
                        <tr key={booking.booking_id}>
                          <td>
                            {booking.guest_name ? <>{booking.guest_name}<br /><small>Ручная запись</small></> : booking.booking_id}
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
                                  manual: Boolean(booking.guest_name),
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
                      {reservations.map((booking) => (
                        <tr key={'reservation-' + booking.booking_id}>
                          <td>{booking.guest_id}<br /><small>{booking.booking_id}</small></td>
                          <td>{booking.seats}</td>
                          <td>{booking.status === 'held' ? 'Ожидает предоплаты' : 'Подтверждена'}</td>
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
          manual={selected.manual}
          sessionDate={date(selected.startsAt, timezone)}
          seats={selected.seats}
          busy={busy}
          onClose={() => setSelected(null)}
          onConfirm={confirmCancel}
        />
      )}
    </div>
  )
}
