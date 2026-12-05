
import {
  money,
  date,
  type Results,
  type Schedule,
} from '../../../api/client'

import { MetricCard } from '../components/MetricCard'
import { Icon } from '../components/Icon'

interface OverviewProps {
  results?: Results
  schedule?: Schedule
  onOpenSchedule: () => void
}

export function Overview({
  results,
  schedule,
  onOpenSchedule,
}: OverviewProps) {
  const sessions = (schedule?.sessions ?? [])
    .filter((s) => s.free_seats > 0)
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
        <p>Результаты повторного заполнения свободных мест</p>
      </div>

      <div className="fs-metrics-grid">
        <MetricCard
          label="Повторно проданные места"
          value={results?.rebooked_seats ?? '—'}
          icon="users"
          description="Места, занятые повторно"
        />

        <MetricCard
          label="Подтверждённые бронирования"
          value={results?.confirmed_bookings ?? '—'}
          icon="bookings"
          description="Новые подтверждённые записи"
        />

        <MetricCard
          label="Стоимость бронирований"
          value={
            results
              ? money(results.booking_value_minor)
              : '—'
          }
          icon="wallet"
          description="Полная стоимость новых записей"
        />

        <MetricCard
          label="Получено предоплат"
          value={
            results
              ? money(results.received_deposits_minor)
              : '—'
          }
          icon="card"
          description="Фактически полученные средства"
        />
      </div>

      <section className="fs-panel">
        <div className="fs-panel-heading">
          <div>
            <h2>Занятия со свободными местами</h2>
            <p>Время московское</p>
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
            <strong>Нет занятий со свободными местами</strong>
            <p>Здесь появятся доступные места.</p>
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
                    <td>{date(session.starts_at)}</td>
                    <td>{session.bookings.length}</td>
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
