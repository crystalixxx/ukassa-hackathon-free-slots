
import { useState } from 'react'
import { StudioPublicLink } from '../components/StudioPublicLink'
import { Icon } from '../components/Icon'
import { money, type WaitlistRow } from '../../../api/client'

const labels = {
  waiting: 'В очереди', offered: 'Предложена дата',
  held: 'Ожидает оплаты', confirmed: 'Бронь подтверждена',
}
const weekdays = ['', 'пн', 'вт', 'ср', 'чт', 'пт', 'сб', 'вс']

export function Waitlist({ requests, publicPath }: { requests?: WaitlistRow[]; publicPath?: string }) {
  const [search, setSearch] = useState('')
  const [status, setStatus] = useState('all')
  const term = search.trim().toLocaleLowerCase('ru')
  const phoneDigits = /^[+\d\s().-]+$/.test(term) ? term.replace(/\D/g, '').replace(/^8(?=\d{10}$)/, '7') : ''
  const filtered = requests?.filter((row) =>
    (status === 'all' || row.status === status) &&
    ([row.guest_name, row.service_name, row.request_id, row.guest_id].some(value => value?.toLocaleLowerCase('ru').includes(term)) ||
      (phoneDigits !== '' && row.guest_phone?.includes(phoneDigits))),
  )

  return (
    <div className="fs-page">
      <div className="fs-page-heading">
        <h1>Лист ожидания</h1>
        <p>
          Управление запросами клиентов на свободные места
        </p>
      </div>

      {publicPath && <StudioPublicLink path={publicPath} />}

      <div className="fs-waitlist-metrics">
        {[
          ['Активные запросы', requests?.filter(row => row.status !== 'confirmed').length],
          ['Ожидают ответа', requests?.filter(row => row.status === 'offered').length],
          ['Выполненные запросы', requests?.filter(row => row.status === 'confirmed').length],
        ].map(([label, count]) => (
          <article className="fs-metric-card" key={label}>
            <div className="fs-metric-top">
              <span className="fs-metric-label">
                {label}
              </span>
              <Icon name="waitlist" size={19} />
            </div>
            <div className="fs-metric-value">{count ?? '—'}</div>
          </article>
        ))}
      </div>

      <section className="fs-panel">
        <div className="fs-panel-heading">
          <div>
            <h2>Запросы клиентов</h2>
            <p>Пожелания и состояние запросов</p>
          </div>
        </div>

        <div className="fs-table-toolbar">
          <div className="fs-search">
            <Icon name="search" size={18} />
            <input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Имя, телефон или занятие"
              aria-label="Поиск по имени, телефону или занятию"
            />
          </div>

          <select
            className="fs-select"
            value={status}
            onChange={(e) => setStatus(e.target.value)}
            aria-label="Статус запроса"
          >
            <option value="all">Все статусы</option>
            {Object.entries(labels).map(([key, label]) => <option key={key} value={key}>{label}</option>)}
          </select>
        </div>

        <div className="fs-table-wrapper">
          <table className="fs-table">
            <thead>
              <tr>
                <th>Клиент</th>
                <th>Пожелания</th>
                <th>Мест</th>
                <th>Бюджет</th>
                <th>Статус</th>
              </tr>
            </thead>
            <tbody>
              {filtered?.map(({ request_id, guest_name, guest_phone, service_name, preferences, status }) => (
                <tr key={request_id}>
                  <td>
                    <div>{guest_name || 'Имя не указано'}</div>
                    {guest_phone ? <a href={'tel:' + guest_phone}>{guest_phone}</a> : <small>Телефон не указан</small>}
                  </td>
                  <td>{service_name}{preferences.windows.map((w, index) => (
                    <div key={index}>{w.weekdays.map(d => weekdays[d]).join(', ')} с {w.earliest_local}</div>
                  ))}</td>
                  <td>{preferences.group_size}</td><td>{preferences.budget_unlimited ? 'Без ограничения' : money(preferences.budget_total_minor)}</td>
                  <td>{labels[status]}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>

        {!filtered?.length && <div className="fs-empty" role="status">
          {!requests ? 'Загружаем заявки…' : requests.length ? 'По этим условиям заявок нет.' : 'Лист ожидания пока пуст.'}
        </div>}
      </section>
    </div>
  )
}
