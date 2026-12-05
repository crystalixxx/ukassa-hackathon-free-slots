
import { createRoot } from 'react-dom/client'
import { Chat } from './features/chat/Chat'
import { Studio } from './features/studio/Studio'
import './style.css'

const isStudio = /^\/studio(?:\/|$)/.test(location.pathname)

function GuestApp() {
  return (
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
            <a href="/" aria-current="page">
              Чат гостя
            </a>
            <a href="/studio">
              Кабинет студии
            </a>
          </nav>
        </div>
      </header>

      <main>
        <Chat />
      </main>

      <footer>
        <span>Свободное место · Локальная демостудия</span>
        <a href="/swagger/">Swagger UI ↗</a>
      </footer>
    </>
  )
}

createRoot(document.getElementById('root')!).render(
  isStudio ? <Studio /> : <GuestApp />
)
