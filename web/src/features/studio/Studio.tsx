import { useEffect, useRef, useState } from 'react'
import {
  studio,
  checked,
  money,
  date,
  problem,
  type Results,
  type Schedule,
} from '../../api/client'

export function Studio() {
  const [schedule, setSchedule] = useState<Schedule>()
  const [results, setResults] = useState<Results>()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const commands = useRef(new Map<string, string>())

  async function load() {
    const [sessions, sales] = await Promise.all([
      studio.GET('/studio/schedule'),
      studio.GET('/studio/results'),
    ])
    setSchedule(checked(sessions))
    setResults(checked(sales))
  }
  async function refresh() {
    setBusy(true)
    setError('')
    try {
      await load()
    } catch (e) {
      setError(problem(e))
    } finally {
      setBusy(false)
    }
  }
  useEffect(() => {
    void refresh()
  }, [])

  async function cancel(id: string) {
    setBusy(true)
    setError('')
    const key = commands.current.get(id) ?? crypto.randomUUID()
    commands.current.set(id, key)
    try {
      checked(
        await studio.POST('/studio/bookings/{id}/cancel', {
          params: { path: { id } },
          body: { command_id: key },
        }),
      )
      await load()
    } catch (e) {
      setError(problem(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <section>
      <div className="title-row">
        <h1>Кабинет студии</h1>
        <button className="secondary" disabled={busy} onClick={refresh}>
          Обновить
        </button>
      </div>
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      {results && (
        <dl className="metrics">
          <div>
            <dt>Повторно занятые места</dt>
            <dd>{results.rebooked_seats}</dd>
          </div>
          <div>
            <dt>Подтверждённые брони</dt>
            <dd>{results.confirmed_bookings}</dd>
          </div>
          <div>
            <dt>Стоимость броней</dt>
            <dd>{money(results.booking_value_minor)}</dd>
          </div>
          <div>
            <dt>Получено предоплат</dt>
            <dd>{money(results.received_deposits_minor)}</dd>
          </div>
        </dl>
      )}
      <div className="sheet">
        <div className="sheet-head">
          <h2>Расписание</h2>
          <small>Время московское</small>
        </div>
        {!schedule && !error && <p className="inset">Загружаем занятия…</p>}
        {schedule?.sessions.length === 0 && <p className="inset">Занятий пока нет.</p>}
        {schedule?.sessions.map((s) => (
          <article key={s.session_id} className="session">
            <h3>{date(s.starts_at)}</h3>
            <p>Свободных мест: {s.free_seats}</p>
            {s.bookings.map((b) => (
              <div className="row" key={b.booking_id}>
                <span>
                  Запись {b.booking_id} · мест: {b.seats}
                </span>
                <button className="secondary" disabled={busy} onClick={() => cancel(b.booking_id)}>
                  Отменить запись
                </button>
              </div>
            ))}
          </article>
        ))}
      </div>
    </section>
  )
}
