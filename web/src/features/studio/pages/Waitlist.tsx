
import { useState } from 'react'
import { Icon } from '../components/Icon'

export function Waitlist() {
  const [search, setSearch] = useState('')
  const [status, setStatus] = useState('all')

  return (
    <div className="fs-page">
      <div className="fs-page-heading">
        <h1>Лист ожидания</h1>
        <p>
          Управление запросами клиентов на свободные места
        </p>
      </div>

      <div className="fs-waitlist-metrics">
        {[
          'Активные запросы',
          'Ожидают ответа',
          'Выполненные запросы',
        ].map((label) => (
          <article className="fs-metric-card" key={label}>
            <div className="fs-metric-top">
              <span className="fs-metric-label">
                {label}
              </span>
              <Icon name="waitlist" size={19} />
            </div>
            <div className="fs-metric-value">—</div>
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
              placeholder="Поиск по запросам"
              aria-label="Поиск по запросам"
              disabled
            />
          </div>

          <select
            className="fs-select"
            value={status}
            onChange={(e) => setStatus(e.target.value)}
            aria-label="Статус запроса"
            disabled
          >
            <option value="all">Все статусы</option>
            <option value="waiting">Ожидает</option>
            <option value="offered">Предложено</option>
            <option value="completed">Выполнен</option>
          </select>
        </div>

        <div className="fs-table-wrapper">
          <table className="fs-table">
            <thead>
              <tr>
                <th>Клиент / запрос</th>
                <th>Пожелания</th>
                <th>Мест</th>
                <th>Бюджет</th>
                <th>Статус</th>
              </tr>
            </thead>
          </table>
        </div>

        <div className="fs-empty fs-waitlist-empty">
          <div className="fs-empty-icon">
            <Icon name="waitlist" size={28} />
          </div>
          <strong>Данные пока недоступны</strong>
          <p>
            Здесь будут отображаться запросы клиентов
            из листа ожидания.
          </p>
        </div>
      </section>
    </div>
  )
}
