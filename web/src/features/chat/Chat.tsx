import { useEffect, useLayoutEffect, useRef, useState, type FormEvent } from 'react'
import { guest, checked, problem, date, type Message } from '../../api/client'
import type { components } from '../../api/schema'
import { CheckoutCard } from '../checkout/CheckoutCard'
import { GuestWaitlist } from './GuestWaitlist'

const notifications: Partial<Record<Message['kind'], string>> = {
  offer: 'Освободились места',
  invoice: 'Счёт на предоплату готов',
  confirmation: 'Бронь подтверждена',
}

function historyKey(message: Message) {
  if (message.offer) return 'offer:' + message.offer.offer_id + ':' + message.offer.version
  if (message.booking_id && message.kind === 'confirmation') return 'confirmation:' + message.booking_id
  return 'message:' + message.message_id
}

function isBookingEvent(message: Message) {
  return message.kind === 'invoice' || message.kind === 'confirmation' ||
    (message.kind === 'text' && message.text === 'Места зарезервированы.')
}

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
  const composer = useRef<HTMLTextAreaElement>(null)
  const bookingCards = new Map<string, string>()
  const confirmations = new Map<string, string>()
  for (const message of messages) {
    if (!message.booking_id || !isBookingEvent(message)) continue
    if (message.kind === 'confirmation') {
      if (!confirmations.has(message.booking_id)) confirmations.set(message.booking_id, message.message_id)
    } else {
      bookingCards.set(message.booking_id, message.message_id)
    }
  }
  for (const message of messages) {
    const id = message.offer && statuses.get(message.offer.offer_id)?.booking_id
    if (id) bookingCards.set(id, message.message_id)
  }
  useLayoutEffect(() => {
    const field = composer.current
    if (!field) return
    field.style.height = 'auto'
    field.style.height = field.scrollHeight + (field.offsetHeight - field.clientHeight) + 'px'
  }, [draft, chatAvailable])

  const [notice, setNotice] = useState<Message>()
  const history = useRef<HTMLDivElement>(null)
  const lastMessage = messages.at(-1)?.message_id

  useEffect(() => {
    const panel = history.current
    if (panel) panel.scrollTop = panel.scrollHeight
  }, [lastMessage])

  useEffect(() => {
    if (!notice) return
    const timer = setTimeout(() => setNotice(undefined), 10000)
    return () => clearTimeout(timer)
  }, [notice])

  const retry = useRef<{ id: string; text: string } | null>(null)
  useEffect(() => {
    const controller = new AbortController()
    let after = ''
    let caughtUp = false
    const seen = new Set<string>()
    let timer: ReturnType<typeof setTimeout>
    async function poll() {
      try {
        const page = checked(
          await guest.GET('/guest/messages', {
            params: { query: after ? { after } : {} },
            signal: controller.signal,
            cache: 'no-store',
          }),
        )
        if (controller.signal.aborted) return
        if (page.messages.length) {
          const fresh = page.messages.filter(message => {
            const key = historyKey(message)
            if (seen.has(key)) return false
            seen.add(key)
            return true
          })
          if (fresh.length) setMessages(previous => {
            const known = new Set(previous.map(historyKey))
            const added = fresh.filter(message => !known.has(historyKey(message)))
            return added.length ? [...previous, ...added] : previous
          })
          if (caughtUp) {
            const newest = [...fresh].reverse().find(message => notifications[message.kind])
            if (newest) setNotice(newest)
          }
        } else {
          caughtUp = true
        }
        after = page.next_cursor || after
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
        <div ref={history} className="messages" role="log" aria-label="История переписки">
          {loading && <p>Загружаем историю…</p>}
          {!loading && !readError && !messages.length && chatAvailable && (
            <div className="empty">
              <h3>Когда вам удобно?</h3>
              <p>
                Напишите, на какое занятие хотите прийти, сколько будет гостей и какой у вас бюджет.
              </p>
            </div>
          )}
          {messages.map((m) => {
            const lifecycle = isBookingEvent(m)
            const confirmed = m.kind === 'confirmation'
            if (m.booking_id && lifecycle &&
                (confirmed ? confirmations : bookingCards).get(m.booking_id) !== m.message_id) return null
            const cardBookingId = m.booking_id ?? (m.offer && statuses.get(m.offer.offer_id)?.booking_id)
            return (
            <article
              key={m.message_id}
              id={'chat-message-' + m.message_id}
              tabIndex={-1}
              className={'bubble' + (m.role === 'guest' ? ' outgoing' : confirmed ? ' booking-confirmation' : '')}
            >
              <small>{m.role === 'guest' ? 'Вы' : 'Студия'}</small>
              {confirmed ? <strong>Бронь подтверждена</strong> : !(m.booking_id && lifecycle) && <p>{m.text}</p>}
              {m.offer && statuses.get(m.offer.offer_id)?.status === 'open' && <small>Ответьте до {date(m.offer.valid_until, timezone)} ({timezone})</small>}
              {(m.offer || (m.booking_id && bookingCards.get(m.booking_id) === m.message_id)) && (
                <CheckoutCard offer={m.offer} bookingId={m.booking_id}
                  timezone={timezone} confirmationInChat={!!cardBookingId && confirmations.has(cardBookingId)}
                  state={m.offer ? statuses.get(m.offer.offer_id) : undefined}
                  waiting={m.offer ? queue?.requests.some(r => r.request_id === statuses.get(m.offer!.offer_id)?.request_id) : false} />
              )}
            </article>
            )
          })}
        </div>
        {notice && (
          <aside className="chat-notice" aria-label="Уведомление чата">
            <div role="status">{notifications[notice.kind]}</div>
            <button type="button" onClick={() => {
              const target = document.getElementById('chat-message-' + ((notice.kind !== 'confirmation' && notice.booking_id && bookingCards.get(notice.booking_id)) || notice.message_id))
              target?.focus({ preventScroll: true })
              target?.scrollIntoView({ block: 'nearest' })
              setNotice(undefined)
            }}>Показать в чате</button>
            <button type="button" className="decline" aria-label="Закрыть уведомление"
              onClick={() => setNotice(undefined)}>×</button>
          </aside>
        )}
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
            ref={composer}
            onKeyDown={event => {
              if (event.key !== 'Enter' || event.shiftKey || event.nativeEvent.isComposing) return
              event.preventDefault()
              event.currentTarget.form?.requestSubmit()
            }}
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
