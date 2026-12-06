
import { useState } from 'react'

import {
  date, money, type PaymentReview,
  type Schedule as ScheduleData,
} from '../../../api/client'

import { Icon } from '../components/Icon'
import { PaymentReviews } from '../components/PaymentReviews'
import { SessionQuota, pendingQuota } from '../components/SessionQuota'
import { MonthCalendar, studioDay, dayTitle } from '../components/MonthCalendar'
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

  const [selectedDay, setSelectedDay] = useState<string>()
  const zone = timezone ?? 'Europe/Moscow'
  const today = studioDay(new Date(), zone)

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

  const counts = new Map<string, number>()
  const pendingDays = new Set<string>()
  for (const session of sessions) {
    const key = studioDay(session.starts_at, zone)
    counts.set(key, (counts.get(key) ?? 0) + 1)
    if (pendingQuota(session.session_id)) pendingDays.add(key)
  }
  const activeDay = selectedDay ?? pendingDays.values().next().value ?? today
  const daySessions = sessions.filter(s => studioDay(s.starts_at, zone) === activeDay)
  const timeLabel = (value: string) => new Intl.DateTimeFormat('ru-RU', {
    hour: '2-digit', minute: '2-digit', timeZone: zone,
  }).format(new Date(value))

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
      ) : (
        <div className="fs-calendar-layout">
          <MonthCalendar selected={activeDay} today={today} counts={counts}
            pendingDays={pendingDays} onSelect={setSelectedDay} />
          <div className="fs-day-schedule">
            <div className="fs-day-heading">
              <h2>{dayTitle(activeDay)}</h2>
              <span>Сеансов: {daySessions.length} · {zone}</span>
            </div>
            {daySessions.length === 0 ? <section className="fs-panel">
              <div className="fs-empty">
                <Icon name="calendar" size={28} />
                <strong>На этот день нет сеансов</strong>
                <p>Выберите другую дату в календаре.</p>
              </div>
            </section> : <div className="fs-schedule-list">
          {daySessions.map(({ reservations = [], ...session }) => (
            <section
              className="fs-panel"
              key={session.session_id}
            >
              <div className="fs-panel-heading">
                <div>
                  <h2>{session.service_name || 'Занятие'}</h2>
                  <p>{timeLabel(session.starts_at)}</p>
                  {session.service_name && <p>{money(session.price_per_seat_minor)} за место ·
                    {' '}{session.deposit_per_seat_minor ? `предоплата ${money(session.deposit_per_seat_minor)}` : 'без предоплаты'}</p>}
                  <p>Передано FreeSlot: {session.published_seats} · Можно выставить ещё: {session.publishable_seats}</p>
                </div>


              </div>

              <div className="fs-session-occupancy">
                <span>Занято: {session.bookings.reduce((n, b) => n + b.seats, 0) + reservations.filter(b => b.status === 'confirmed').reduce((n, b) => n + b.seats, 0)}</span>
                <span>В резерве: {reservations.filter(b => b.status === 'held').reduce((n, b) => n + b.seats, 0)}</span>
                <span className="fs-session-free">Свободно в FreeSlot: {session.free_seats}</span>
                <span>Вне квоты: {session.publishable_seats}</span>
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
            </div>}
          </div>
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
