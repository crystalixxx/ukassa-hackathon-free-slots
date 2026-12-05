import { useState, type FormEvent } from 'react'
import { checked, problem, studio, type Catalog, type StudioProfile } from '../../../api/client'

interface Props {
  profile?: StudioProfile
  onImported: (profile: StudioProfile) => void
}

interface Lesson {
  id: string
  bookings: string[]
}

const newLesson = (): Lesson => ({ id: crypto.randomUUID(), bookings: [] })
const localZone = Intl.DateTimeFormat().resolvedOptions().timeZone
const guestPattern = '[A-Za-z0-9][A-Za-z0-9_\\-]{0,63}'

function readCatalog(data: FormData, lessons: Lesson[], profile: StudioProfile): Catalog {
  const field = (name: string) => String(data.get(name) ?? '').trim()
  const services = new Map<string, string>()
  const sessions = lessons.map(({ id, bookings }) => {
    const name = field(id + '-name')
    if (!name) throw new Error('Введите название услуги.')
    const service = services.get(name) ?? profile.services.find(s => s.name === name)?.service_id
      ?? (profile.configured ? 'service-' + id : 'service-' + (services.size + 1))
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
      deposit_per_seat_minor: deposit, starts_at: new Date(field(id + '-start')).toISOString(),
      bookings: initial,
    }
  })
  return { services: Array.from(services, ([name, service_id]) => ({ name, service_id })), sessions }
}

export function Onboarding({ profile, onImported }: Props) {
  const [lessons, setLessons] = useState<Lesson[]>(() => [newLesson()])
  const [fileMode, setFileMode] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [invite, setInvite] = useState('')

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy || !profile) return
    const data = new FormData(event.currentTarget)
    setError('')
    setBusy(true)
    try {
      if (profile.has_upcoming_sessions) {
        setInvite('')
        const issued = checked(await studio.POST('/studio/guest-sessions', {
          body: { guest_id: String(data.get('guest')).trim() },
        }))
        const link = new URL('/chat', window.location.origin)
        link.hash = new URLSearchParams({ guest_token: issued.guest_token }).toString()
        setInvite(link.href)
        return
      }
      let catalog: Catalog
      if (fileMode) {
        const file = data.get('catalog')
        if (!(file instanceof File) || !file.size) throw new Error('Выберите файл каталога.')
        try {
          catalog = JSON.parse(await file.text())
        } catch {
          throw new Error('Проверьте синтаксис JSON в файле каталога.')
        }
      } else {
        catalog = readCatalog(data, lessons, profile)
      }
      if (Array.isArray(catalog?.sessions) && !catalog.sessions.some(s => Date.parse(s?.starts_at) > Date.now())) {
        throw new Error('В расписании нужно хотя бы одно предстоящее занятие. Проверьте даты и часовой пояс.')
      }
      onImported(checked(await studio.PUT('/studio/onboarding', { body: catalog })))
    } catch (e) {
      setError(problem(e))
    } finally {
      setBusy(false)
    }
  }

  function changeBookings(id: string, bookings: string[]) {
    setLessons(previous => previous.map(lesson => lesson.id === id ? { ...lesson, bookings } : lesson))
  }

  if (!profile) return <p role="status">Загружаем профиль студии…</p>
  return (
    <div className="fs-page">
      <div className="fs-page-heading">
        <h1>Подключение студии</h1>
        <p>{profile.name} · {profile.timezone}</p>
      </div>
      {profile.configured && !profile.has_upcoming_sessions && <p>Все занятия завершились. Добавьте предстоящие даты. Предыдущие записи и гостевые ссылки сохранятся.</p>}
      <form className="fs-panel fs-onboarding" onSubmit={submit}>
        <fieldset disabled={busy}>
          <legend>{profile.has_upcoming_sessions ? 'Пригласить гостя' : profile.configured ? 'Предстоящие занятия' : 'Первичное расписание'}</legend>
          {profile.has_upcoming_sessions ? (
            <label>Идентификатор гостя
              <input name="guest" required maxLength={64} pattern={guestPattern} placeholder="guest-01"
                title="Латинские буквы, цифры, дефис или подчёркивание" onChange={() => setInvite('')} />
            </label>
          ) : (
            <>
              <label>Способ загрузки
                <select value={fileMode ? 'file' : 'form'} onChange={e => { setFileMode(e.target.value === 'file'); setError('') }}>
                  <option value="form">Заполнить занятия</option>
                  <option value="file">Импортировать JSON</option>
                </select>
              </label>
              {fileMode ? <label>Каталог услуг, занятий и исходных записей
                <input type="file" name="catalog" accept=".json,application/json" required />
              </label> : <>
                {lessons.map(({ id, bookings }, index) => (
                  <fieldset key={id} className="fs-lesson">
                    <legend>Занятие {index + 1}</legend>
                    <div className="fs-fields">
                      <label>Название услуги<input required maxLength={180} name={id + '-name'} /></label>
                      <label>Начало ({localZone})<input type="datetime-local" required name={id + '-start'} /></label>
                      <label>Вместимость<input type="number" min="1" defaultValue="1" required name={id + '-capacity'} /></label>
                      <label>Цена за место, ₽<input type="number" min="0" step="0.01" required name={id + '-price'} /></label>
                      <label>Предоплата за место, ₽<input type="number" min="0" step="0.01" defaultValue="0" required name={id + '-deposit'} /></label>
                    </div>
                    {bookings.map((ref, n) => <div key={ref} className="fs-form-row">
                      <label>Мест в записи {n + 1}<input type="number" min="1" defaultValue="1" required name={ref} /></label>
                      <button type="button" className="fs-text-button" onClick={() => changeBookings(id, bookings.filter(b => b !== ref))}>Убрать запись</button>
                    </div>)}
                    <div className="fs-form-row">
                      <button type="button" className="fs-text-button" onClick={() => changeBookings(id, [...bookings, crypto.randomUUID()])}>Добавить исходную запись</button>
                      {lessons.length > 1 && <button type="button" className="fs-text-button" onClick={() => setLessons(lessons.filter(s => s.id !== id))}>Убрать занятие</button>}
                    </div>
                  </fieldset>
                ))}
                <button type="button" className="fs-button" onClick={() => setLessons([...lessons, newLesson()])}>Добавить занятие</button>
              </>}
            </>
          )}
          <button type="submit" className="fs-button">{busy ? 'Сохраняем…' : profile.has_upcoming_sessions ? 'Выдать ссылку' : 'Сохранить расписание'}</button>
        </fieldset>
        {error && <p className="fs-error" role="alert">{error}</p>}
        {invite && <>
          <label>Персональная ссылка гостя<input readOnly value={invite} onFocus={e => e.currentTarget.select()} /></label>
          <a href={invite} target="_blank" rel="noopener noreferrer">Открыть чат гостя</a>
        </>}
      </form>
    </div>
  )
}
