import { randomId } from '../../api/randomId'
import { useGuest } from '../../api/guestContext'
import { useRef, useState, type FormEvent } from 'react'
import { checked, money, problem } from '../../api/client'
import type { components } from '../../api/schema'

import { Icon } from '../studio/components/Icon'

type Request = components['schemas']['WaitRequest']
type Preferences = components['schemas']['Preferences']
type Queue = components['schemas']['GuestWaitlist']
const days = ['Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб', 'Вс']
type Thread = components['schemas']['RequestThread']
export function budgetText(p: Preferences) {
  return p.budget_unlimited
    ? 'Без ограничения по цене'
    : 'До ' + money(p.budget_total_minor) + ' за группу'
}
export function timeText(w: Preferences['windows'][number]) {
  const day =
    w.local_date ||
    (w.weekdays.length === 7 ? 'Любой день' : w.weekdays.map((d) => days[d - 1]).join(', '))
  return w.earliest_local === '00:00' ? day : day + ' с ' + w.earliest_local
}

function RequestForm({
  queue,
  thread,
  request,
  onSave,
  onClose,
}: {
  queue: Queue
  thread: Thread
  request?: Request
  onSave: () => void
  onClose: () => void
}) {
  const guest = useGuest()
  const prior = request?.preferences
  const [chosenService, setChosenService] = useState('')
  const [name, setName] = useState('')
  const [phone, setPhone] = useState('')
  const service = thread.service_id || chosenService
  const [unlimited, setUnlimited] = useState(prior?.budget_unlimited ?? false)
  const [size, setSize] = useState(String(prior?.group_size ?? 1))
  const [budget, setBudget] = useState(prior ? String(prior.budget_total_minor / 100) : '')
  const [windows, setWindows] = useState<Preferences['windows']>(
    prior?.windows ?? [{ weekdays: [], earliest_local: '' }],
  )
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const retry = useRef<{ body: string; key: string } | null>(null)

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (busy) return
    if (windows.some((w) => !w.weekdays.length)) {
      setError('Выберите дни для каждого времени.')
      return
    }
    const preferences = {
      service_id: service,
      group_size: Number(size),
      budget_unlimited: unlimited,
      budget_total_minor: unlimited ? 0 : Math.round(Number(budget) * 100),
      windows,
    }
    const contact = { guest_name: name.trim(), guest_phone: phone.trim() }
    const body = JSON.stringify({ preferences, ...(!request && contact) })
    if (retry.current?.body !== body) retry.current = { body, key: randomId() }
    const command_id = retry.current.key
    setBusy(true)
    setError('')
    try {
      if (request) {
        checked(
          await guest.PATCH('/guest/wait-requests/{id}', {
            params: { path: { id: request.request_id } },
            body: { preferences, command_id, expected_version: request.version },
          }),
        )
      } else {
        checked(
          await guest.POST('/guest/wait-requests', {
            body: { preferences, command_id, thread_id: thread.request_id, ...contact },
          }),
        )
      }
      onSave()
    } catch (e) {
      setError(problem(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <form className="guest-request-form" onSubmit={submit}>
      <fieldset disabled={busy}>
        <legend>{request ? 'Изменить пожелания' : 'Заявка на занятие'}</legend>
        <div className="guest-fields">
          {!request && (
            <>
              <label>
                Имя или ФИО
                <input required autoComplete="name" minLength={2} maxLength={80}
                  value={name} onChange={(e) => setName(e.target.value)} />
              </label>
              <label>
                Телефон для связи
                <input required type="tel" autoComplete="tel" maxLength={40}
                  placeholder="+7 900 123-45-67" value={phone} onChange={(e) => setPhone(e.target.value)} />
              </label>
            </>
          )}
          {!thread.service_id && (
            <label>
              Занятие
              <select
                required
                value={chosenService}
                onChange={(e) => setChosenService(e.target.value)}
              >
                <option value="">Выберите занятие</option>
                {queue.services.map((s) => (
                  <option key={s.service_id} value={s.service_id}>
                    {s.name}
                  </option>
                ))}
              </select>
            </label>
          )}
          <label>
            Количество гостей
            <input
              required
              type="number"
              min="1"
              max="2147483647"
              step="1"
              value={size}
              onChange={(e) => setSize(e.target.value)}
            />
          </label>
          {!unlimited && (
            <label>
              Бюджет за всю группу, ₽
              <input
                required
                type="number"
                min="0"
                max="90071992547409"
                step="0.01"
                value={budget}
                onChange={(e) => setBudget(e.target.value)}
              />
            </label>
          )}
          <label>
            <input
              type="checkbox"
              checked={unlimited}
              onChange={(e) => setUnlimited(e.target.checked)}
            />
            Без ограничения по цене
          </label>
        </div>
        {windows.map((w, index) => (
          <fieldset key={index}>
            <legend>Дни и время ({queue.timezone})</legend>
            <label>
              Конкретная дата
              <input
                type="date"
                value={w.local_date ?? ''}
                onChange={(e) => {
                  const local_date = e.target.value
                  const day = local_date
                    ? ((new Date(local_date + 'T00:00:00Z').getUTCDay() + 6) % 7) + 1
                    : 0
                  setWindows(
                    windows.map((row, j) =>
                      j === index
                        ? {
                            ...row,
                            local_date: local_date || undefined,
                            weekdays: day ? [day] : [],
                          }
                        : row,
                    ),
                  )
                }}
              />
            </label>
            {!w.local_date && (
              <div className="guest-days">
                {days.map((day, i) => (
                  <label key={day}>
                    <input
                      type="checkbox"
                      checked={w.weekdays.includes(i + 1)}
                      onChange={(e) => {
                        const weekdays = e.target.checked
                          ? [...w.weekdays, i + 1].sort()
                          : w.weekdays.filter((d) => d !== i + 1)
                        setWindows(
                          windows.map((row, j) => (j === index ? { ...w, weekdays } : row)),
                        )
                      }}
                    />
                    {day}
                  </label>
                ))}
              </div>
            )}
            <label>
              Начало не раньше
              <input
                type="time"
                required
                value={w.earliest_local}
                onChange={(e) =>
                  setWindows(
                    windows.map((row, j) =>
                      j === index ? { ...w, earliest_local: e.target.value } : row,
                    ),
                  )
                }
              />
            </label>
            {windows.length > 1 && (
              <button
                className="decline"
                type="button"
                onClick={() => setWindows(windows.filter((_, j) => j !== index))}
              >
                Убрать время
              </button>
            )}
          </fieldset>
        ))}
        {windows.length < 14 && (
          <button
            className="decline"
            type="button"
            onClick={() => setWindows([...windows, { weekdays: [], earliest_local: '' }])}
          >
            Ещё дни и время
          </button>
        )}
        {error && (
          <p role="alert" className="error">
            {error}
          </p>
        )}
        <div className="offer-actions">
          <button type="submit">
            {busy ? 'Сохраняем…' : request ? 'Сохранить пожелания' : 'Встать в очередь'}
          </button>
          {onClose && (
            <button type="button" className="decline" onClick={onClose}>
              Закрыть
            </button>
          )}
        </div>
      </fieldset>
    </form>
  )
}

export function GuestWaitlist({
  queue,
  thread,
  manual,
  refresh,
  chatAvailable,
}: {
  queue: Queue
  thread: Thread
  manual: boolean
  refresh: () => void
  chatAvailable?: boolean
}) {
  const guest = useGuest()
  const request = queue.requests.find((r) => r.request_id === thread.request_id)
  const [editing, setEditing] = useState(manual)
  const [leaving, setLeaving] = useState(false)
  const [notice, setNotice] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const key = useRef<string | null>(null)
  async function leave() {
    if (busy) return
    setBusy(true)
    key.current ??= randomId()
    try {
      checked(
        await guest.POST('/guest/waitlist/leave', {
          body: { command_id: key.current, request_id: thread.request_id },
        }),
      )
      setLeaving(false)
      setNotice('Заявка закрыта.')
      refresh()
    } catch (e) {
      setError(problem(e))
    } finally {
      setBusy(false)
    }
  }
  if (thread.status !== 'draft' && !request) return notice && thread.status === 'closed' ? <p role="status">{notice}</p> : null
  return (
    <section className="guest-queue" aria-label="Условия заявки">
      {request && (
        <div className="guest-request">
          <div className="guest-request-status"><i />{queue.offer_states.some(
            offer => offer.request_id === thread.request_id && offer.status === 'open',
          ) ? 'Есть предложение' : 'В очереди'}</div>
          <h3>{queue.services.find(s => s.service_id === thread.service_id)?.name}</h3>
          <div className="guest-request-detail"><Icon name="users" size={18} /><span>Гостей: {request.preferences.group_size}</span></div>
          {request.preferences.windows.map((w, i) => (
            <div className="guest-request-detail" key={i}>
              <Icon name="calendar" size={18} /><span>{timeText(w)} · {queue.timezone === 'Europe/Moscow' ? 'МСК' : queue.timezone}</span>
            </div>
          ))}
          <div className="guest-request-budget">
            <span>Общий бюджет</span>
            <strong>{request.preferences.budget_unlimited ? 'Без ограничения' : money(request.preferences.budget_total_minor)}</strong>
          </div>
        </div>
      )}
      {editing || (thread.status === 'draft' && chatAvailable === false) ? (
        <RequestForm
          queue={queue}
          thread={thread}
          request={request}
          onSave={() => {
            setNotice(request ? 'Пожелания сохранены.' : 'Заявка сохранена. Предложение появится в чате.')
            setEditing(false)
            refresh()
          }}
          onClose={() => setEditing(false)}
        />
      ) : (
        <button className="decline guest-edit-request" onClick={() => {setNotice(''); setEditing(true)}}>
          {request ? 'Изменить пожелания' : 'Заполнить форму'}
        </button>
      )}
      {leaving ? (
        <div>
          <p>Закрыть эту заявку?</p>
          <div className="offer-actions">
            <button disabled={busy} onClick={() => void leave()}>
              Да, закрыть
            </button>
            <button className="decline" onClick={() => setLeaving(false)}>
              Оставить
            </button>
          </div>
        </div>
      ) : (
        <button className="decline guest-leave" onClick={() => {setNotice(''); setLeaving(true)}}>
          Закрыть заявку
        </button>
      )}
      {notice && <p role="status">{notice}</p>}
      {error && <p role="alert">{error}</p>}
    </section>
  )
}
