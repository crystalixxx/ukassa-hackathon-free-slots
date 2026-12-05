import { createRoot } from 'react-dom/client'
import { Chat } from './features/chat/Chat'
import { Studio } from './features/studio/Studio'
import './style.css'

const studio = location.pathname.replace(/\/$/, '') === '/studio'
createRoot(document.getElementById('root')!).render(
  <>
    <header>
      <div className="bar">
        <a className="brand" href="/">
          <span className="mark" aria-hidden="true">
            с
          </span>
          Свободное место
        </a>
        <nav aria-label="Разделы">
          <a href="/" aria-current={!studio ? 'page' : undefined}>
            Чат гостя
          </a>
          <a href="/studio" aria-current={studio ? 'page' : undefined}>
            Кабинет студии
          </a>
        </nav>
      </div>
    </header>
    <main>{studio ? <Studio /> : <Chat />}</main>
    <footer>
      <span>Свободное место · Локальная демостудия</span>
      <a href="/swagger/">Swagger UI ↗</a>
    </footer>
  </>,
)
