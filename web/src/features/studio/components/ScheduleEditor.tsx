import { randomId } from '../../../api/randomId'
import { useState, useRef, type FormEvent } from 'react'
import { checked, problem, studio, type Catalog, type StudioProfile } from '../../../api/client'

interface Lesson {
  id: string
  bookings: string[]
  weekly: boolean
}

const newLesson = (): Lesson => ({ id: randomId(), bookings: [], weekly: false })
function readCatalog(data: FormData, lessons: Lesson[], profile: StudioProfile): Catalog {
  const field = (name: string) => String(data.get(name) ?? '').trim()
  const services = new Map<string, string>()
  const sessions = lessons.map(({ id, bookings, weekly }) => {
    const name = field(id + '-name')
    if (!name) throw new Error('Введите название услуги.')
    const service = services.get(name) ?? profile.services.find(s => s.name === name)?.service_id
      ?? 'service-' + id
    services.set(name, service)
    const price = Math.round(Number(field(id + '-price')) * 100)
    const deposit = Math.round(Number(field(id + '-deposit')) * 100)
    const capacity = Number(field(id + '-capacity'))
    const initial = bookings.map(ref => ({ ref, seats: Number(field(ref)) }))
    if (deposit > price) throw new Error('Предоплата превышает стоимость занятия.')
    if (initial.reduce((sum, b) => sum + b.seats, 0) > capacity) {
      throw new Error('В исходных записях больше мест, чем в занятии.')
    }
    return {
      ref: id, service_id: service, capacity, price_per_seat_minor: price,
      deposit_per_seat_minor: deposit, starts_local: field(id + '-start'),
      weekly_count: weekly ? Number(field(id + '-count')) : 1,
      bookings: initial,
    }
  })
  return { services: Array.from(services, ([name, service_id]) => ({ name, service_id })), sessions }
}

interface Props {
  profile: StudioProfile
  initial?: boolean
  onSaved: (profile: StudioProfile) => void
  onClose?: () => void
}

export function ScheduleEditor({ profile, initial = false, onSaved, onClose }: Props) {
  const [lessons, setLessons] = useState<Lesson[]>(() => [newLesson()])
  const [fileMode, setFileMode] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const retry = useRef<{ payload: string; key: string } | null>(null)

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy) return
    const data = new FormData(event.currentTarget)
    setError('')
    setBusy(true)
    try {
      let catalog: Catalog
      if (fileMode) {
        const file = data.get('catalog')
        if (!(file instanceof File) || !file.size) throw new Error('Выберите файл каталога.')
        try { catalog = JSON.parse(await file.text()) }
        catch { throw new Error('Проверьте синтаксис JSON в файле каталога.') }
      } else {
        catalog = readCatalog(data, lessons, profile)
      }
      if (initial) {
        onSaved(checked(await studio.PUT('/studio/onboarding', { body: catalog })))
      } else {
        const payload = JSON.stringify(catalog)
        if (retry.current?.payload !== payload) retry.current = { payload, key: randomId() }
        onSaved(checked(await studio.POST('/studio/schedule', { body: { command_id: retry.current.key, catalog } })))
      }
    } catch (e) { setError(problem(e)) }
    finally { setBusy(false) }
  }

  function changeBookings(id: string, bookings: string[]) {
    setLessons(rows => rows.map(row => row.id === id ? { ...row, bookings } : row))
  }

  return <form className="fs-panel fs-onboarding" onSubmit={submit}>
    <fieldset disabled={busy}>
      <legend>{initial ? 'Первичное расписание' : 'Добавить в расписание'}</legend>
      <datalist id="schedule-services">{profile.services.map(s => <option key={s.service_id} value={s.name} />)}</datalist>
      <label>Способ загрузки
        <select value={fileMode ? 'file' : 'form'} onChange={e => { setFileMode(e.target.value === 'file'); setError('') }}>
          <option value="form">Заполнить занятия</option>
          <option value="file">Импортировать JSON</option>
        </select>
      </label>
      {fileMode ? <label>Каталог услуг, занятий и исходных записей
        <input type="file" name="catalog" accept=".json,application/json" required />
      </label> : <>
        {lessons.map(({ id, bookings, weekly }, index) => (
          <fieldset key={id} className="fs-lesson">
            <legend>Занятие {index + 1}</legend>
            <div className="fs-fields">
              <label>Название услуги<input list="schedule-services" required maxLength={180} name={id + '-name'} /></label>
              <label>Начало ({profile.timezone})<input type="datetime-local" required name={id + '-start'} /></label>
              <label>Повторение<select value={weekly ? 'weekly' : 'once'} onChange={event => {
                const repeat = event.target.value === 'weekly'
                setLessons(rows => rows.map(row => row.id === id ? { ...row, weekly: repeat } : row))
              }}>
                <option value="once">Однократно</option>
                <option value="weekly">Каждую неделю</option>
              </select></label>
              {weekly && <label>Всего занятий, включая первое<input required type="number" min="1" max="52" defaultValue="4" name={id + '-count'} /></label>}
              <label>Вместимость<input type="number" min="1" defaultValue="1" required name={id + '-capacity'} /></label>
              <label>Цена за место, ₽<input type="number" min="0" step="0.01" required name={id + '-price'} /></label>
              <label>Предоплата за место, ₽<input type="number" min="0" step="0.01" defaultValue="0" required name={id + '-deposit'} /></label>
            </div>
            {bookings.map((ref, n) => <div key={ref} className="fs-form-row">
              <label>{weekly ? 'Мест на первую дату в записи' : 'Мест в записи'} {n + 1}<input type="number" min="1" defaultValue="1" required name={ref} /></label>
              <button type="button" className="fs-text-button" onClick={() => changeBookings(id, bookings.filter(b => b !== ref))}>Убрать запись</button>
            </div>)}
            <div className="fs-form-row">
              <button type="button" className="fs-text-button" onClick={() => changeBookings(id, [...bookings, randomId()])}>Добавить исходную запись</button>
              {lessons.length > 1 && <button type="button" className="fs-text-button" onClick={() => setLessons(lessons.filter(s => s.id !== id))}>Убрать занятие</button>}
            </div>
          </fieldset>
        ))}
        <button type="button" className="fs-button" onClick={() => setLessons([...lessons, newLesson()])}>Добавить занятие</button>
      </>}
      <div className="fs-form-row">
        <button type="submit" className="fs-button">{busy ? 'Сохраняем…' : initial ? 'Сохранить расписание' : 'Сохранить занятия'}</button>
        {onClose && <button type="button" className="fs-text-button" onClick={onClose}>Закрыть</button>}
      </div>
    </fieldset>
    {error && <p className="fs-error" role="alert">{error}</p>}
  </form>
}
