import { randomId } from '../../../api/randomId'
import { useState, type FormEvent } from 'react'
import { studio, checked, groupAmount, problem, type Schedule } from '../../../api/client'

const labels = {
  publish: 'Передать места FreeSlot',
  book: 'Записать вручную',
  withdraw: 'Вернуть свободные места',
}
type Action = keyof typeof labels
type Session = Omit<Schedule['sessions'][number], 'reservations'>
type QuotaCommand = { action: Action; seats: number; command_id: string; guest_name?: string; expected_free_seats?: number }

const storageKey = (sessionId: string) => 'freeslot.pending-quota.' + sessionId

export function pendingQuota(sessionId: string): QuotaCommand | undefined {
  try {
    const raw = sessionStorage.getItem(storageKey(sessionId))
    if (!raw) return
    const saved = JSON.parse(raw)
    if (saved && Object.hasOwn(labels, saved.action) && Number.isSafeInteger(saved.seats)
      && saved.seats > 0 && typeof saved.command_id === 'string' && saved.command_id
      && (saved.action !== 'book' || typeof saved.guest_name === 'string')
      && (saved.expected_free_seats === undefined || (Number.isSafeInteger(saved.expected_free_seats) && saved.expected_free_seats >= 0))) return saved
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
  const [mode, setMode] = useState<'edit' | 'book'>()
  const [quantity, setQuantity] = useState('1')
  const [initialFree, setInitialFree] = useState(session.free_seats)
  const [name, setName] = useState('')
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const maximum = session.free_seats + session.publishable_seats
  const changed = initialFree !== session.free_seats
  const target = Number(quantity)
  const delta = target - initialFree

  function start(next: 'edit' | 'book') {
    setMode(next)
    setInitialFree(session.free_seats)
    setQuantity(String(next === 'edit' ? session.free_seats : 1))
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
        if ([400, 404, 409].includes(result.response.status)) {
          sessionStorage.removeItem(storageKey(session.session_id))
          setPending(undefined)
          if (result.response.status === 409) {
            setMode(undefined)
            throw new Error('Остаток мест изменился или мест недостаточно. Проверьте обновлённый остаток и повторите действие.')
          }
        }
        checked(result)
      })
      sessionStorage.removeItem(storageKey(session.session_id))
      setPending(undefined)
      const messages = {
        publish: `Передано FreeSlot мест: ${command.seats}.`,
        book: `${command.guest_name} — запись подтверждена. Мест: ${command.seats}.`,
        withdraw: `Возвращено мест: ${command.seats}. Теперь их можно открыть в расписании студии.`,
      }
      setNotice(messages[command.action])
      setMode(undefined)
    } catch (e) {
      setError(problem(e))
    }
  }

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (!mode || busy) return
    if (!quantity.trim() || !Number.isSafeInteger(target) || target < (mode === 'book' ? 1 : 0)) {
      setError('Введите целое допустимое количество мест.')
      return
    }
    if (mode === 'book') {
      if (target > session.free_seats) {
        setError(`Свободно в FreeSlot: ${session.free_seats}. Уменьшите количество мест.`)
        return
      }
      if (!name.trim()) { setError('Укажите имя гостя.'); return }
      await send({ action: 'book', seats: target, command_id: randomId(), guest_name: name.trim() })
      return
    }
    if (changed) {
      setError('Остаток изменился. Обновите значение перед сохранением.')
      return
    }
    if (target > maximum) {
      setError(`Можно указать от 0 до ${maximum} мест. Остальные места уже заняты или зарезервированы.`)
      return
    }
    if (delta === 0) { setMode(undefined); setNotice('Количество мест не изменилось.'); return }
    await send({ action: delta > 0 ? 'publish' : 'withdraw', seats: Math.abs(delta),
      expected_free_seats: initialFree, command_id: randomId() })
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
    {!mode ? <>
      <div className="fs-form-row">
        <button type="button" className="fs-button" disabled={busy || maximum === 0}
          onClick={() => start('edit')}>Изменить свободные места</button>
        <button type="button" className="fs-button" disabled={busy || session.free_seats === 0}
          onClick={() => start('book')}>Записать вручную</button>
      </div>
      {notice && <p role="status">{notice}</p>}
      {error && <p className="fs-error" role="alert">{error} Свободно сейчас: {session.free_seats}.</p>}
    </> : <form onSubmit={submit} noValidate>
      <strong>{mode === 'edit' ? 'Изменить свободные места FreeSlot' : 'Записать вручную'}</strong>
      <p>{mode === 'book'
        ? 'Гость займёт места в FreeSlot. Оплату по ручной записи принимает студия.'
        : 'Меняется только свободная квота FreeSlot. Записи и резервы на оплату сохраняются.'}</p>
      <p>Свободно сейчас: <strong>{session.free_seats}</strong>{mode === 'edit' && ` · Допустимо: 0–${maximum}`}</p>
      {mode === 'edit' && changed && <div role="status">
        Остаток изменился с {initialFree} до {session.free_seats}.
        {' '}<button type="button" className="fs-text-button" disabled={busy}
          onClick={() => { setInitialFree(session.free_seats); setQuantity(String(session.free_seats)); setError('') }}>Обновить значение</button>
      </div>}
      <div className="fs-form-row">
        {mode === 'book' && <label>Имя гостя<input required maxLength={160} value={name}
          disabled={busy} onChange={e => setName(e.target.value)} autoFocus /></label>}
        <label>{mode === 'edit' ? 'Новый остаток' : 'Количество мест'}<input type="number" min={mode === 'edit' ? 0 : 1}
          max={mode === 'edit' ? maximum : session.free_seats} step="1" value={quantity} required
          disabled={busy} autoFocus={mode === 'edit'} onChange={e => setQuantity(e.target.value)} /></label>
      </div>
      {mode === 'book' && Number.isSafeInteger(target) && target > 0 && target <= session.free_seats && (
        <div aria-live="polite">
          <p>Стоимость за группу: {groupAmount(session.price_per_seat_minor * target, target)}</p>
          <p>{session.deposit_per_seat_minor
            ? 'Из них предоплата: ' + groupAmount(session.deposit_per_seat_minor * target, target)
            : 'Без предоплаты'}</p>
        </div>
      )}
      {mode === 'edit' && quantity.trim() && Number.isSafeInteger(target) && delta !== 0 &&
        <p>{delta > 0
          ? `Будет передано мест: ${delta}. Сначала заблокируйте их в основном расписании студии.`
          : `Будет возвращено мест: ${-delta}. Откройте их в основном расписании после сохранения.`}</p>}
      {error && <p className="fs-error" role="alert">{error}</p>}
      <div className="fs-form-row">
        <button type="submit" className="fs-button" disabled={busy || (mode === 'edit' && changed)}>
          {busy ? 'Сохраняем…' : mode === 'edit' ? 'Сохранить' : 'Записать'}
        </button>
        <button type="button" className="fs-text-button" disabled={busy} onClick={() => { setMode(undefined); setError('') }}>Назад</button>
      </div>
    </form>}
  </div>
}
