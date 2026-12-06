import { useRef, useState, type FormEvent } from 'react'
import { checked, guest, money, problem } from '../../api/client'
import type { components } from '../../api/schema'
import { Icon } from '../studio/components/Icon'

type Request = components['schemas']['WaitRequest']
type Preferences = components['schemas']['Preferences']
type Queue = components['schemas']['GuestWaitlist']
const days = ['Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб', 'Вс']
const fullDays = ['Понедельник', 'Вторник', 'Среда', 'Четверг', 'Пятница', 'Суббота', 'Воскресенье']
const notices = {
  saved: 'Заявка сохранена. Предложение появится в чате.',
  updated: 'Пожелания сохранены.',
  left: 'Вы вышли из очереди. Оформленные брони сохраняются.',
}

function RequestForm({ queue, request, onSave, onClose }: {
  queue: Queue
  request?: Request
  onSave: () => void
  onClose?: () => void
}) {
  const prior = request?.preferences
  const [service, setService] = useState(prior?.service_id ?? queue.services[0]?.service_id ?? '')
  const [size, setSize] = useState(String(prior?.group_size ?? 1))
  const [budget, setBudget] = useState(prior ? String(prior.budget_total_minor / 100) : '')
  const [windows, setWindows] = useState<Preferences['windows']>(prior?.windows ?? [{ weekdays: [], earliest_local: '' }])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const retry = useRef<{ body: string; key: string } | null>(null)

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (busy) return
    if (windows.some(w => !w.weekdays.length)) { setError('Выберите дни для каждого времени.'); return }
    const preferences = { service_id: service, group_size: Number(size), budget_total_minor: Math.round(Number(budget) * 100), windows }
    const body = JSON.stringify(preferences)
    if (retry.current?.body !== body) retry.current = { body, key: crypto.randomUUID() }
    const command_id = retry.current.key
    setBusy(true)
    setError('')
    try {
      if (request) {
        checked(await guest.PATCH('/guest/wait-requests/{id}', { params: { path: { id: request.request_id } },
          body: { preferences, command_id, expected_version: request.version } }))
      } else {
        checked(await guest.POST('/guest/wait-requests', { body: { preferences, command_id } }))
      }
      onSave()
    } catch (e) { setError(problem(e)) }
    finally { setBusy(false) }
  }

  return <form className="guest-request-form" onSubmit={submit}>
    <fieldset disabled={busy}>
      <legend>{request ? 'Изменить пожелания' : 'Заявка на занятие'}</legend>
      <label>Занятие<select required value={service} onChange={e => setService(e.target.value)}>
        {queue.services.map(s => <option key={s.service_id} value={s.service_id}>{s.name}</option>)}
      </select></label>
      <div className="guest-fields">
        <label>Количество гостей<input required type="number" min="1" max="2147483647" step="1" value={size} onChange={e => setSize(e.target.value)} /></label>
        <label>Общий бюджет (макс.), ₽<input required type="number" min="0" max="90071992547409" step="0.01" value={budget} onChange={e => setBudget(e.target.value)} /></label>
      </div>
      {windows.map((w, index) => <fieldset key={index}>
        <legend>Дни и время ({queue.timezone === 'Europe/Moscow' ? 'МСК' : queue.timezone})</legend>
        <label>Конкретная дата
          <input type="date" value={w.local_date ?? ''} onChange={e => {
            const local_date = e.target.value
            const day = local_date ? (new Date(local_date + 'T00:00:00Z').getUTCDay() + 6) % 7 + 1 : 0
            setWindows(windows.map((row, j) => j === index
              ? { ...row, local_date: local_date || undefined, weekdays: day ? [day] : [] }
              : row))
          }} />
        </label>
        {!w.local_date && <div className="guest-days">{days.map((day, i) => <label key={day}>
          <input type="checkbox" checked={w.weekdays.includes(i+1)} onChange={e => {
            const weekdays = e.target.checked ? [...w.weekdays, i+1].sort() : w.weekdays.filter(d => d !== i+1)
            setWindows(windows.map((row, j) => j === index ? { ...w, weekdays } : row))
          }} />{day}
        </label>)}</div>}
        <label>Начало не раньше<input type="time" required value={w.earliest_local} onChange={e =>
          setWindows(windows.map((row, j) => j === index ? { ...w, earliest_local:e.target.value } : row))} /></label>
        {windows.length > 1 && <button className="decline" type="button" onClick={() => setWindows(windows.filter((_, j) => j !== index))}>Убрать время</button>}
      </fieldset>)}
      {windows.length < 14 && <button className="decline" type="button" onClick={() => setWindows([...windows, { weekdays: [], earliest_local:'' }])}>Ещё дни и время</button>}
      {error && <p role="alert" className="error">{error}</p>}
      <div className="offer-actions">
        <button type="submit">{busy ? 'Сохраняем…' : request ? 'Сохранить пожелания' : 'Встать в очередь'}</button>
        {onClose && <button type="button" className="decline" onClick={onClose}>Закрыть</button>}
      </div>
    </fieldset>
  </form>
}

export function GuestWaitlist({ queue, chatAvailable, refresh }: {
  queue: Queue
  chatAvailable?: boolean
  refresh: () => void
}) {
  const [editing, setEditing] = useState<Request | 'new'>()
  const [leaving, setLeaving] = useState(false)
  const [busy, setBusy] = useState(false)
  const [notice, setNotice] = useState<keyof typeof notices>()
  const [error, setError] = useState('')
  const leaveKey = useRef<string | null>(null)
  const booked = queue.offer_states.some(o => o.status === 'held' || o.status === 'confirmed')
  const showForm = editing || (!booked && chatAvailable === false && !queue.requests.length)
  async function leave() {
    if (busy) return
    setBusy(true)
    setError('')
    leaveKey.current ??= crypto.randomUUID()
    try {
      checked(await guest.POST('/guest/waitlist/leave', { body: { command_id: leaveKey.current } }))
      leaveKey.current = null
      setLeaving(false)
      setEditing(undefined)
      setNotice('left')
      refresh()
    } catch (e) { setError(problem(e)) }
    finally { setBusy(false) }
  }

  return <section className="guest-queue" aria-label="Лист ожидания">
    {queue.requests.map(req => {
      const offers = queue.offer_states.filter(o => o.request_id === req.request_id)
      const held = offers.some(o => o.status === 'held')
      const offered = offers.some(o => o.status === 'open')
      return <div key={req.request_id} className="guest-request">
        <div className={'guest-request-status' + (held ? ' held' : '')}><i />{held ? 'Места зарезервированы' : offered ? 'Есть предложение' : 'В листе ожидания'}</div>
        <h3>{queue.services.find(s => s.service_id === req.preferences.service_id)?.name ?? 'Занятие'}</h3>
        <div className="guest-request-detail"><Icon name="users" size={18} /><span>Гостей: {req.preferences.group_size}</span></div>
        {req.preferences.windows.map((w,i) => <div className="guest-request-detail" key={i}>
          <Icon name="calendar" size={18} /><div>{w.local_date ? w.local_date.split('-').reverse().join('.') : w.weekdays.map(d => fullDays[d-1]).join(', ')}<p>С {w.earliest_local} · {queue.timezone === 'Europe/Moscow' ? 'МСК' : queue.timezone}</p></div>
        </div>)}
        <div className="guest-request-budget"><span>Общий бюджет</span><strong>{money(req.preferences.budget_total_minor)}</strong></div>
        <button type="button" className="decline guest-edit-request" onClick={() => {setNotice(undefined);setEditing(req)}}>Изменить пожелания</button>
      </div>
    })}
    {showForm && queue.services.length > 0 ? <RequestForm key={typeof editing === 'object' ? editing.request_id + ':' + editing.version : 'new'}
      queue={queue} request={typeof editing === 'object' ? editing : undefined}
      onClose={editing ? () => setEditing(undefined) : undefined}
      onSave={() => {setNotice(typeof editing === 'object' ? 'updated' : 'saved');setEditing(undefined);refresh()}} />
      : !queue.requests.length && (queue.services.length
        ? <button type="button" className="decline" onClick={() => {setNotice(undefined);setEditing('new')}}>{booked ? 'Оставить ещё одну заявку' : 'Заявка на занятие'}</button>
        : <p>Студия ещё не добавила занятия.</p>)}
    {queue.can_leave && (leaving ? <div>
      <p>Снять все ваши заявки с подбора? Оформленные брони сохранятся.</p>
      <div className="offer-actions">
        <button type="button" disabled={busy} onClick={() => void leave()}>Подтвердить выход</button>
        <button type="button" className="decline" disabled={busy} onClick={() => setLeaving(false)}>Остаться</button>
      </div>
    </div> : <button type="button" className="decline guest-leave" onClick={() => {setError('');setLeaving(true)}}>Выйти из очереди</button>)}
    {notice && (!booked || queue.requests.length > 0 || notice === 'left') && <p role="status">{notices[notice]}</p>}
    {error && <p role="alert" className="error">{error}</p>}
  </section>
}
