import { useEffect, useRef, useState, type FormEvent } from 'react'
import { guest, checked, problem, date, type Message } from '../../api/client'
import type { components } from '../../api/schema'
import { CheckoutCard } from '../checkout/CheckoutCard'
import { GuestWaitlist } from './GuestWaitlist'
import { Icon } from '../studio/components/Icon'
import { Logo } from '../studio/components/Logo'
import './guest-chat.css'

export function Chat({ timezone = 'Europe/Moscow', studioName }: { timezone?: string; studioName?: string }) {
  const [messages, setMessages] = useState<Message[]>([])
  const [queue, setQueue] = useState<components['schemas']['GuestWaitlist']>()
  const [queueError, setQueueError] = useState('')
  const [refreshKey, setRefreshKey] = useState(0)
  const [chatAvailable, setChatAvailable] = useState<boolean>()
  const statuses = new Map(queue?.offer_states.map(offer => [offer.offer_id, offer]))
  const [draft, setDraft] = useState('')
  const [sending, setSending] = useState(false)
  const [loading, setLoading] = useState(true)
  const [readError, setReadError] = useState('')
  const [sendError, setSendError] = useState('')
  const retry = useRef<{ id: string; text: string } | null>(null)
  const history = useRef<HTMLDivElement>(null)
  const followHistory = useRef(true)
  useEffect(() => {
    if (followHistory.current && history.current) {
      history.current.scrollTop = history.current.scrollHeight
    }
  }, [messages.length, loading])
  useEffect(() => {
    const controller = new AbortController()
    let after = ''
    let timer: ReturnType<typeof setTimeout>
    async function poll() {
      try {
        const page = checked(
          await guest.GET('/guest/messages', {
            params: { query: after ? { after } : {} },
            signal: controller.signal,
          }),
        )
        if (controller.signal.aborted) return
        setMessages((previous) => [...previous, ...page.messages])
        after = page.next_cursor
        setChatAvailable(page.chat_available)
        setReadError('')
      } catch (e) {
        if (!controller.signal.aborted) setReadError(problem(e))
      }
      if (!controller.signal.aborted) {
        setLoading(false)
        timer = setTimeout(poll, 1500)
      }
    }
    void poll()
    return () => {
      controller.abort()
      clearTimeout(timer)
    }
  }, [])

  useEffect(() => {
    const controller = new AbortController()
    let timer: ReturnType<typeof setTimeout>
    async function poll() {
      try {
        const data = checked(await guest.GET('/guest/wait-requests', { signal: controller.signal }))
        if (controller.signal.aborted) return
        setQueue(data)
        setQueueError('')
      } catch (e) {
        if (!controller.signal.aborted) setQueueError(problem(e))
      }
      if (!controller.signal.aborted) timer = setTimeout(poll, 2000)
    }
    void poll()
    return () => { controller.abort(); clearTimeout(timer) }
  }, [refreshKey])

  async function send(event: FormEvent) {
    event.preventDefault()
    const text = draft.trim()
    if (!text || sending) return
    if (retry.current?.text !== text) retry.current = { id: crypto.randomUUID(), text }
    setSending(true)
    setSendError('')
    try {
      checked(await guest.POST('/guest/messages', { body: { message_id: retry.current.id, text } }))
      retry.current = null
      setDraft('')
    } catch (e) {
      setSendError(problem(e))
    } finally {
      setSending(false)
    }
  }

  return (
    <section className="guest-chat">
      <div className="guest-page-intro">
        <div>
          <div className="guest-eyebrow">Запись на занятия</div>
          <h1>{studioName || 'Свободное место'}</h1>
          <p>Подберём удобное время и сообщим, когда появятся места.</p>
        </div>
        <a className="guest-jump" href="#guest-preferences"><Icon name="waitlist" size={17} /> Мои заявки</a>
      </div>
      <div className="guest-chat-layout">
        <section className="guest-conversation" aria-label="Чат гостя">
          <header className="guest-conversation-header">
            <div className="guest-studio-avatar"><Icon name="store" size={23} /></div>
            <div className="guest-conversation-title">
              <h2>{studioName || 'Чат со студией'}</h2>
              <p>Помощник по записи</p>
            </div>
            <span className={'guest-connection' + (readError || chatAvailable === false ? ' is-unavailable' : chatAvailable === true ? ' is-available' : '')}>
              <span aria-hidden="true" />
              {readError ? 'Нет связи' : chatAvailable === false ? 'Запись через форму' : chatAvailable === true ? 'Чат доступен' : 'Подключение'}
            </span>
          </header>
          <div className="messages" role="log" aria-label="История переписки" ref={history}
            onScroll={e => {
              const el = e.currentTarget
              followHistory.current = el.scrollHeight - el.scrollTop - el.clientHeight < 96
            }}>
            {loading && <p className="guest-loading" role="status">Загружаем историю…</p>}
            {!loading && !readError && !messages.length && (
              <div className="guest-welcome">
                <div className="guest-welcome-icon"><Logo size={42} /></div>
                <h3>Найдём для вас свободное место</h3>
                <p>{chatAvailable ? 'Расскажите, на какое занятие хотите прийти, сколько будет гостей и какой у вас бюджет.' : 'Укажите пожелания в форме заявки. Мы сообщим, когда появится подходящее предложение.'}</p>
                {chatAvailable && <div className="guest-example">
                  <span>Например</span>
                  «Хотим вдвоём на занятие в пятницу после 19:00, бюджет до 6 000 ₽ за двоих».
                </div>}
              </div>
            )}
            {messages.map((m) => (
              <article key={m.message_id} className={'guest-message' + (m.role === 'guest' ? ' outgoing' : '')}>
                {m.role !== 'guest' && <div className="guest-message-avatar"><Logo size={22} /></div>}
                <div className="guest-message-body">
                  <small className="guest-message-author">{m.role === 'guest' ? 'Вы' : 'Студия'}</small>
                  <div className={'bubble ' + (m.role === 'guest' ? 'outgoing' : '')}>
                    {m.text && <p>{m.text}</p>}
                    {m.offer && statuses.get(m.offer.offer_id)?.status === 'open' && <small className="guest-offer-expiry">Ответьте до {date(m.offer.valid_until, timezone)} ({timezone})</small>}
                    {(m.offer || m.booking_id) && (
                      <CheckoutCard offer={m.offer} bookingId={m.booking_id}
                        timezone={timezone} state={m.offer ? statuses.get(m.offer.offer_id) : undefined}
                        waiting={m.offer ? queue?.requests.some(r => r.request_id === statuses.get(m.offer!.offer_id)?.request_id) : false} />
                    )}
                  </div>
                </div>
              </article>
            ))}
          </div>
          {readError && <p className="error guest-inline-error" role="alert">{readError}</p>}
          {chatAvailable === false && <div className="guest-fallback">
            <Icon name="waitlist" size={20} />
            <div><strong>Запись через форму</strong><p>Чат сейчас недоступен. Заявки и бронирование работают через форму и карточки предложений.</p>
              <a href="#guest-preferences">Перейти к заявкам</a></div>
          </div>}
          {chatAvailable === true && <form className="compose" onSubmit={send}>
            <label htmlFor="draft" className="guest-sr-only">Ваше сообщение</label>
            <div className="guest-composer">
              <textarea
                id="draft"
                rows={2}
                placeholder="Напишите, когда вам удобно…"
                value={draft}
                disabled={sending}
                onChange={(e) => setDraft(e.target.value)}
              />
              <button type="submit" className="guest-send" aria-label={sending ? 'Отправляем…' : 'Отправить сообщение'} title="Отправить сообщение" disabled={!draft.trim() || sending}>
                {sending ? <span className="guest-spinner" aria-hidden="true" /> : <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="M22 2 7 17M22 2l-5 20-5-10L2 7l20-5Z" /></svg>}
              </button>
            </div>
            {sendError && <p className="error" role="alert">{sendError}</p>}
            <p className="guest-composer-note">Предложения и подтверждения бронирования появятся здесь.</p>
          </form>}
        </section>
        <aside className="guest-preferences" id="guest-preferences" aria-label="Мои заявки">
          <div className="guest-preferences-heading">
            <div className="guest-section-icon"><Icon name="waitlist" size={19} /></div>
            <div><h2>Мои заявки</h2><p>Управляйте своими пожеланиями</p></div>
            {queue && <span className="guest-count">{queue.requests.length}</span>}
          </div>
          <div className="guest-preferences-body">
            {queueError && <p className="error" role="alert">{queueError}</p>}
            {!queue && !queueError && <p className="guest-loading">Загружаем заявки…</p>}
            {queue && <GuestWaitlist queue={queue} chatAvailable={chatAvailable} refresh={() => setRefreshKey(k => k + 1)} />}
          </div>
          <div className="guest-help">
            <Icon name="calendar" size={20} />
            <div><strong>Как это работает</strong><p>Оставьте пожелания. Когда появятся подходящие места, вы получите предложение и сможете забронировать их.</p></div>
          </div>
        </aside>
      </div>
      <footer className="guest-footer"><Logo size={18} /> Свободное место <span>·</span> Сервис записи на занятия</footer>
    </section>
  )
}
