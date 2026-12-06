import './month-calendar.css'

export function studioDay(value: string | Date, timezone: string): string {
  const parts = new Intl.DateTimeFormat('en-CA', {
    timeZone: timezone, year: 'numeric', month: '2-digit', day: '2-digit',
  }).formatToParts(new Date(value))
  const get = (type: string) => parts.find(p => p.type === type)?.value ?? ''
  return `${get('year')}-${get('month')}-${get('day')}`
}

function calendarDate(key: string) {
  return new Date(key + 'T12:00:00Z')
}

function keyOf(value: Date) {
  return value.toISOString().slice(0, 10)
}

export function dayTitle(key: string) {
  return new Intl.DateTimeFormat('ru-RU', {
    weekday: 'long', day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC',
  }).format(calendarDate(key))
}

interface Props {
  selected: string
  today: string
  counts: Map<string, number>
  pendingDays: Set<string>
  onSelect: (key: string) => void
}

export function MonthCalendar({ selected, today, counts, pendingDays, onSelect }: Props) {
  const first = calendarDate(selected.slice(0, 7) + '-01')
  const year = first.getUTCFullYear()
  const month = first.getUTCMonth()
  const offset = (first.getUTCDay() + 6) % 7
  const length = new Date(Date.UTC(year, month + 1, 0)).getUTCDate()
  const cells = Math.ceil((offset + length) / 7) * 7
  const title = new Intl.DateTimeFormat('ru-RU', {
    month: 'long', year: 'numeric', timeZone: 'UTC',
  }).format(first)
  function move(amount: number) {
    const next = keyOf(new Date(Date.UTC(year, month + amount, 1, 12)))
    onSelect(next.slice(0, 7) === today.slice(0, 7) ? today : next)
  }
  return <section className="fs-panel fs-month-calendar" aria-label="Календарь занятий">
    <div className="fs-calendar-header">
      <h2>{title}</h2>
      <div className="fs-calendar-nav">
        <button type="button" className="fs-button" aria-label="Предыдущий месяц" onClick={() => move(-1)}>‹</button>
        <button type="button" className="fs-button" onClick={() => onSelect(today)}>Сегодня</button>
        <button type="button" className="fs-button" aria-label="Следующий месяц" onClick={() => move(1)}>›</button>
      </div>
    </div>
    <div className="fs-calendar-grid">
      {['Пн','Вт','Ср','Чт','Пт','Сб','Вс'].map(d => <span className="fs-calendar-weekday" key={d}>{d}</span>)}
      {Array.from({ length: cells }, (_, i) => {
        const d = new Date(Date.UTC(year, month, i - offset + 1, 12))
        const key = keyOf(d)
        const count = counts.get(key) ?? 0
        const pending = pendingDays.has(key)
        const outside = d.getUTCMonth() !== month
        const label = `${dayTitle(key)}. Занятий в расписании: ${count}${pending ? '. Есть незавершённая операция' : ''}`
        return <button type="button" key={key}
          className={['fs-calendar-day', outside && 'is-outside', key === today && 'is-today', key === selected && 'is-selected'].filter(Boolean).join(' ')}
          aria-pressed={key === selected} aria-current={key === today ? 'date' : undefined}
          aria-label={label} title={label}
          onClick={() => onSelect(key)}>
          <span>{d.getUTCDate()}</span>
          <span className="fs-calendar-markers" aria-hidden="true">
            {count > 0 && <span className="fs-calendar-count">{count}<span className="fs-calendar-unit"> зан.</span></span>}
            {pending && <span className="fs-calendar-pending">!</span>}
          </span>
        </button>
      })}
    </div>
    <div className="fs-calendar-legend"><span><i /> Количество занятий за день</span><span><b /> Сегодня</span></div>
  </section>
}
