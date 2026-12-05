import { useEffect, useRef, useState, type FormEvent } from 'react'
import { guest, checked, problem, date, type Message } from '../../api/client'
import type { components } from '../../api/schema'
import { CheckoutCard } from '../checkout/CheckoutCard'
import { GuestWaitlist } from './GuestWaitlist'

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
    <section className="fs-page chat">
      <div className="fs-page-heading">
        <h1>Чат гостя</h1>
        {studioName && <p>{studioName}</p>}
      </div>
      <div className="fs-panel">
        <div className="messages" role="log" aria-label="История переписки">
          {loading && <p>Загружаем историю…</p>}
          {!loading && !readError && !messages.length && chatAvailable && (
            <div className="empty">
              <h3>Когда вам удобно?</h3>
              <p>
                Напишите, на какое занятие хотите прийти, сколько будет гостей и какой у вас бюджет.
              </p>
            </div>
          )}
          {messages.map((m) => (
            <article
              key={m.message_id}
              className={'bubble ' + (m.role === 'guest' ? 'outgoing' : '')}
            >
              <small>{m.role === 'guest' ? 'Вы' : 'Студия'}</small>
              <p>{m.text}</p>
              {m.offer && statuses.get(m.offer.offer_id)?.status === 'open' && <small>Ответьте до {date(m.offer.valid_until, timezone)} ({timezone})</small>}
              {(m.offer || m.booking_id) && (
                <CheckoutCard offer={m.offer} bookingId={m.booking_id}
                  timezone={timezone} state={m.offer ? statuses.get(m.offer.offer_id) : undefined}
                  waiting={m.offer ? queue?.requests.some(r => r.request_id === statuses.get(m.offer!.offer_id)?.request_id) : false} />
              )}
            </article>
          ))}
        </div>
        {readError && (
          <p className="error" role="alert">
            {readError}
          </p>
        )}
        {queueError && <p className="error" role="alert">{queueError}</p>}
        {chatAvailable === false && <p className="compose">Чат с ИИ сейчас недоступен. Заявки и бронирование работают через форму и карточки предложений.</p>}
        {queue && <GuestWaitlist queue={queue} chatAvailable={chatAvailable} refresh={() => setRefreshKey(k => k + 1)} />}
        {chatAvailable === true && <form className="compose" onSubmit={send}>
          <label htmlFor="draft">Ваше сообщение</label>
          <textarea
            id="draft"
            rows={2}
            placeholder="Например, вдвоём в пятницу после семи…"
            value={draft}
            disabled={sending}
            onChange={(e) => setDraft(e.target.value)}
          />
          {sendError && (
            <p className="error" role="alert">
              {sendError}
            </p>
          )}
          <button disabled={!draft.trim() || sending}>
            {sending ? 'Отправляем…' : 'Отправить'}
          </button>
        </form>}
      </div>
    </section>
  )
}
