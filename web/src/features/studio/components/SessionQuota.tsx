import { useState, type FormEvent } from 'react'
import { studio, checked, problem, type Schedule } from '../../../api/client'

const labels = {
  publish: 'Выставить места',
  book: 'Записать вручную',
  withdraw: 'Забрать свободные места',
}
type Action = keyof typeof labels
type Session = Omit<Schedule['sessions'][number], 'reservations'>
type QuotaCommand = { action: Action; seats: number; command_id: string; guest_name?: string }

const storageKey = (sessionId: string) => 'freeslot.pending-quota.' + sessionId

export function pendingQuota(sessionId: string): QuotaCommand | undefined {
  try {
    const raw = sessionStorage.getItem(storageKey(sessionId))
    if (!raw) return
    const saved = JSON.parse(raw)
    if (saved && Object.hasOwn(labels, saved.action) && Number.isSafeInteger(saved.seats)
      && saved.seats > 0 && typeof saved.command_id === 'string' && saved.command_id
      && (saved.action !== 'book' || typeof saved.guest_name === 'string')) return saved
  } catch {
    // Writes must succeed before a new command can be sent.
  }
}

interface Props {
  session: Session
  busy: boolean
  mutate: (run: () => Promise<unknown>) => Promise<void>
}

export function SessionQuota({ session, busy, mutate }: Props) {
  const [pending, setPending] = useState(() => pendingQuota(session.session_id))
  const [action, setAction] = useState<Action>()
  const [quantity, setQuantity] = useState('1')
  const [name, setName] = useState('')
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const limit = (kind: Action) => kind === 'publish' ? session.publishable_seats : session.free_seats

  function start(kind: Action) {
    setAction(kind)
    setQuantity('1')
    setName('')
    setError('')
    setNotice('')
  }

  async function send(command: QuotaCommand) {
    setError('')
    try {
      await mutate(async () => {
        sessionStorage.setItem(storageKey(session.session_id), JSON.stringify(command))
        setPending(command)
        const result = await studio.POST('/studio/sessions/{id}/quota', {
          params: { path: { id: session.session_id } }, body: command,
        })
        // Preserve the key until the UI can report success. A network failure
        // at any point, including while reloading the schedule, can be retried.
        if ([400, 404, 409].includes(result.response.status)) {
          sessionStorage.removeItem(storageKey(session.session_id))
          setPending(undefined)
        }
        checked(result)
      })
      sessionStorage.removeItem(storageKey(session.session_id))
      setPending(undefined)
      const messages = {
        publish: `Выставлено мест: ${command.seats}.`,
        book: `${command.guest_name} — запись подтверждена. Мест: ${command.seats}.`,
        withdraw: `Возвращено мест: ${command.seats}. Теперь их можно открыть в расписании студии.`,
      }
      setNotice(messages[command.action])
      setAction(undefined)
    } catch (e) {
      setError(problem(e))
    }
  }

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (!action || busy) return
    const seats = Number(quantity)
    if (!Number.isSafeInteger(seats) || seats < 1 || seats > limit(action)) {
      setError(`Доступно мест для этой операции: ${limit(action)}.`)
      return
    }
    await send({ action, seats, command_id: crypto.randomUUID(),
      ...(action === 'book' ? { guest_name: name.trim() } : {}) })
  }

  if (pending) return <div className="fs-quota">
    <strong>{labels[pending.action]} · мест: {pending.seats}{pending.guest_name && ` · ${pending.guest_name}`}</strong>
    <p role="status">{busy ? 'Проверяем результат…' : 'Результат операции ещё не получен. Повтор с тем же номером безопасен.'}</p>
    {error && <p className="fs-error" role="alert">{error}</p>}
    <button type="button" className="fs-button" disabled={busy} onClick={() => void send(pending)}>Завершить операцию</button>
  </div>

  if (Date.parse(session.starts_at) <= Date.now()) {
    return (notice || error) ? <p role="status">{notice || error}</p> : null
  }
  return <div className="fs-quota">
    {!action ? <>
      <div className="fs-form-row">
        {(Object.keys(labels) as Action[]).map(kind =>
          <button key={kind} type="button" className="fs-button"
            disabled={busy || limit(kind) < 1} onClick={() => start(kind)}>{labels[kind]}</button>)}
      </div>
      {notice && <p role="status">{notice}</p>}
      {error && <p className="fs-error" role="alert">{error}</p>}
    </> : <form onSubmit={submit}>
      <strong>{labels[action]}</strong>
      <p>{action === 'publish'
        ? 'Сначала отметьте эти места в своём расписании как занятые под FreeSlot.'
        : action === 'withdraw' ? 'Откройте места в своём расписании после подтверждения возврата.'
          : 'Гость займёт места в FreeSlot. Оплату по ручной записи принимает студия.'}</p>
      <div className="fs-form-row">
        {action === 'book' && <label>Имя гостя<input required maxLength={160} value={name}
          disabled={busy} onChange={e => setName(e.target.value)} autoFocus /></label>}
        <label>Количество мест<input type="number" min="1" step="1" value={quantity} required
          disabled={busy} autoFocus={action !== 'book'} onChange={e => setQuantity(e.target.value)} /></label>
        <span>Доступно: {limit(action)}</span>
      </div>
      {error && <p className="fs-error" role="alert">{error}</p>}
      <div className="fs-form-row">
        <button type="submit" className="fs-button" disabled={busy || (action === 'book' && !name.trim())}>
          {busy ? 'Сохраняем…' : labels[action]}
        </button>
        <button type="button" className="fs-text-button" disabled={busy} onClick={() => setAction(undefined)}>Назад</button>
      </div>
    </form>}
  </div>
}
