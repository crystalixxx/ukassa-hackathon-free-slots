import { createRoot } from 'react-dom/client'
import { useEffect, useState } from 'react'
import { checked, guest, problem } from './api/client'
import { enterStudio } from './api/publicEntry'
import { GuestClientContext } from './api/guestContext'
import { Chat } from './features/chat/Chat'
import { Studio } from './features/studio/Studio'
import { Logo } from './features/studio/components/Logo'
import './style.css'

async function legacyGuest(signal: AbortSignal) {
  if (!sessionStorage.getItem('freeslot.guest')) throw new Error('Для входа откройте ссылку вашей студии.')
  const session = checked(await guest.GET('/guest/session', { signal }))
  return { client: guest, name: session.studio_name }
}

function GuestApp({ publicStudio }: { publicStudio?: string }) {
  const [access, setAccess] = useState<Awaited<ReturnType<typeof enterStudio>>>()
  const [error, setError] = useState('')
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    const controller = new AbortController()
    setError('')
    if (publicStudio === '') {
      setError('Студия не найдена. Проверьте ссылку.')
      return
    }
    const opening = publicStudio ? enterStudio(publicStudio, controller.signal) : legacyGuest(controller.signal)
    void opening.then(data => {
      if (!controller.signal.aborted) setAccess(data)
    }).catch(e => {
      if (!controller.signal.aborted) setError(problem(e))
    })
    return () => controller.abort()
  }, [publicStudio, attempt])
  return <div className="guest-app">
    <header className="fs-header">
      <a className="guest-brand" href={publicStudio === undefined ? '/chat' : location.pathname}>
        <Logo size={28} />Свободное место
      </a>
      {publicStudio === undefined && <a href="/studio">Кабинет студии</a>}
    </header>
    <main className="fs-content">
      {access ? <GuestClientContext.Provider value={access.client}>
        <Chat studioName={access.name} />
      </GuestClientContext.Provider> : error ? <div>
        <p className="error" role="alert">{error}</p>
        <button onClick={() => setAttempt(n => n + 1)}>Попробовать снова</button>
      </div> : <p role="status">Открываем страницу студии…</p>}
    </main>
  </div>
}

const path = location.pathname
const publicRoute = /^\/s(?:\/|$)/.test(path)
const studioId = /^\/s\/([A-Za-z0-9][A-Za-z0-9_-]{0,63})\/?$/.exec(path)?.[1]
createRoot(document.getElementById('root')!).render(
  publicRoute ? <GuestApp publicStudio={studioId ?? ''} /> : /^\/chat\/?$/.test(path) ? <GuestApp /> : <Studio />
)
