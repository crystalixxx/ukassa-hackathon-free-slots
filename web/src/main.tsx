
import { createRoot } from 'react-dom/client'
import { useEffect, useState } from 'react'
import { guest } from './api/client'
import { Chat } from './features/chat/Chat'
import { Studio } from './features/studio/Studio'
import { Logo } from './features/studio/components/Logo'
import './style.css'

function GuestApp() {
  const [studio, setStudio] = useState<{ studio_name: string; timezone: string }>()
  useEffect(() => {
    const controller = new AbortController()
    void guest.GET('/guest/session', { signal: controller.signal }).then(({ data }) => {
      if (data && !controller.signal.aborted) setStudio(data)
    }).catch(() => {}) // The chat handles and displays session errors on its own requests.
    return () => controller.abort()
  }, [])
  return (
    <div className="guest-app">
      <header className="fs-header">
        <a className="guest-brand" href="/chat">
          <Logo size={28} />
          Свободное место
        </a>
        <a href="/studio">Кабинет студии</a>
      </header>
      <main className="fs-content">
        <Chat timezone={studio?.timezone} studioName={studio?.studio_name} />
      </main>
    </div>
  )
}

createRoot(document.getElementById('root')!).render(
  /^\/chat\/?$/.test(location.pathname) ? <GuestApp /> : <Studio />
)
