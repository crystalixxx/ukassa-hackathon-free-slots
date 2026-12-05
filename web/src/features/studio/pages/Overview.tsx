
import {
  money,
  date,
  type Results,
  type Schedule,
} from '../../../api/client'

import { MetricCard } from '../components/MetricCard'
import { Icon } from '../components/Icon'

interface OverviewProps {
  timezone?: string
  results?: Results
  schedule?: Schedule
  onOpenSchedule: () => void
}

export function Overview({
  results,
  timezone,
  schedule,
  onOpenSchedule,
}: OverviewProps) {
  const sessions = (schedule?.sessions ?? [])
    .filter((s) => s.free_seats > 0 && Date.parse(s.starts_at) > Date.now())
    .sort(
      (a, b) =>
        new Date(a.starts_at).getTime() -
        new Date(b.starts_at).getTime(),
    )
    .slice(0, 5)

  return (
    <div className="fs-page">
      <div className="fs-page-heading">
        <h1>Обзор</h1>
        <p>Результаты бронирований через гостевой чат</p>
      </div>

      <div className="fs-metrics-grid">
        <MetricCard
          label="Повторно проданные места"
          value={results?.rebooked_seats ?? '—'}
          icon="users"
          description="Места, занятые через чат"
        />

        <MetricCard
          label="Подтверждённые бронирования"
          value={results?.confirmed_bookings ?? '—'}
          icon="bookings"
          description="Подтверждённые записи из чата"
        />

        <MetricCard
          label="Стоимость бронирований"
          value={
            results
              ? money(results.booking_value_minor)
              : '—'
          }
          icon="wallet"
          description="Стоимость подтверждённых записей из чата"
        />

        <MetricCard
          label="Получено предоплат"
          value={
            results
              ? money(results.received_deposits_minor)
              : '—'
          }
          icon="card"
          description="Предоплаты по подтверждённым записям из чата"
        />
      </div>

      <section className="fs-panel">
        <div className="fs-panel-heading">
          <div>
            <h2>Свободные места в FreeSlot</h2>
            <p>{timezone}</p>
          </div>

          <button
            className="fs-text-button"
            onClick={onOpenSchedule}
          >
            Расписание
            <Icon name="chevron" size={15} />
          </button>
        </div>

        {!schedule ? (
          <div className="fs-empty">
            Данные расписания пока недоступны
          </div>
        ) : sessions.length === 0 ? (
          <div className="fs-empty">
            <Icon name="calendar" size={30} />
            <strong>Нет свободных мест в FreeSlot</strong>
            <p>Выберите занятие в расписании, чтобы выставить места.</p>
          </div>
        ) : (
          <div className="fs-table-wrapper">
            <table className="fs-table">
              <thead>
                <tr>
                  <th>Дата и время</th>
                  <th>Бронирования</th>
                  <th>Свободные места</th>
                </tr>
              </thead>

              <tbody>
                {sessions.map((session) => (
                  <tr key={session.session_id}>
                    <td>{date(session.starts_at, timezone)}</td>
                    <td>{session.bookings.length + (session.reservations?.length ?? 0)}</td>
                    <td>
                      <span className="fs-status fs-status-success">
                        {session.free_seats}
                      </span>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  )
}
