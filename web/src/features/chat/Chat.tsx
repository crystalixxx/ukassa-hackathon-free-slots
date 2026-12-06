import { useEffect, useLayoutEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { guest, checked, problem, date, money, type Message } from '../../api/client'
import type { components } from '../../api/schema'
import { CheckoutCard } from '../checkout/CheckoutCard'
import { GuestWaitlist } from './GuestWaitlist'
import { Logo } from '../studio/components/Logo'
import { Icon } from '../studio/components/Icon'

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
  const historyContent = useRef<HTMLDivElement>(null)
  const pinned = useRef(true)
  const [away, setAway] = useState(false)
  const [accepted, setAccepted] = useState<Record<string, string>>({})
  const [serviceNames, setServiceNames] = useState<Record<string, string>>({})

  function scrollBottom() {
    pinned.current = true
    if (history.current) history.current.scrollTop = history.current.scrollHeight
    setAway(false)
  }

  // Follow incoming messages immediately after React commits them, before paint.
  // ResizeObserver also handles asynchronous checkout updates and composer resizing.
  useLayoutEffect(() => {
    const el = history.current
    if (pinned.current && el) el.scrollTop = el.scrollHeight
  }, [messages, loading, chatAvailable, readError, sendError, queue, accepted])

  useLayoutEffect(() => {
    const el = history.current
    const content = historyContent.current
    if (!el || !content) return
    const observer = new ResizeObserver(() => {
      if (pinned.current) el.scrollTop = el.scrollHeight
    })
    observer.observe(content)
    observer.observe(el)
    return () => observer.disconnect()
  }, [])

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
        if (page.messages.length) setMessages(previous => [...previous, ...page.messages.filter(m => !previous.some(p => p.message_id === m.message_id))])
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
        setServiceNames(previous => {
          const next = { ...previous }
          for (const offer of data.offer_states) {
            const request = data.requests.find(r => r.request_id === offer.request_id)
            const service = data.services.find(s => s.service_id === request?.preferences.service_id)
            if (service) next[offer.offer_id] = service.name
          }
          return next
        })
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
      scrollBottom()
    } catch (e) {
      setSendError(problem(e))
    } finally {
      setSending(false)
    }
  }

  // Keep the entire conversation, but render one live checkout per offer/booking.
  // The key stays tied to the offer when a booking is accepted and events arrive.
  const bookingByOffer = new Map(Object.entries(accepted))
  for (const state of queue?.offer_states ?? []) {
    if (state.booking_id) bookingByOffer.set(state.offer_id, state.booking_id)
  }
  for (const m of messages) {
    if (m.offer && m.booking_id) bookingByOffer.set(m.offer.offer_id, m.booking_id)
  }
  const offerByBooking = new Map(Array.from(bookingByOffer, ([offer, booking]) => [booking, offer]))
  type Card = { last: number; offer?: Message['offer']; bookingId?: string }
  const cards = new Map<string, Card>()
  function cardKey(m: Message) {
    const bookingId = m.booking_id ?? m.invoice?.booking_id
    const offerId = m.offer?.offer_id ?? (bookingId ? offerByBooking.get(bookingId) : undefined)
    return offerId ? 'offer:' + offerId : bookingId ? 'booking:' + bookingId : undefined
  }
  messages.forEach((m, index) => {
    const key = cardKey(m)
    if (!key) return
    const previous = cards.get(key)
    const offer = m.offer ?? previous?.offer
    cards.set(key, {
      last: index, offer,
      bookingId: m.booking_id ?? m.invoice?.booking_id ?? (offer ? bookingByOffer.get(offer.offer_id) : undefined) ?? previous?.bookingId,
    })
  })

  const items: ReactNode[] = []
  messages.forEach((m, index) => {
    const key = cardKey(m)
    const card = key ? cards.get(key) : undefined
    const event = m.kind === 'invoice' || m.kind === 'confirmation' ||
      (m.role !== 'guest' && !!m.booking_id && m.text === 'Места зарезервированы.')
    const state = m.offer ? statuses.get(m.offer.offer_id) : undefined
    items.push(event ? (
      <article key={m.message_id} className="guest-event">
        <span className={'guest-event-icon' + (m.kind === 'invoice' ? ' invoice' : '')}>
          <Icon name={m.kind === 'invoice' ? 'bookings' : 'check'} size={17} />
        </span>
        <div><strong>{m.text}</strong>
          {m.kind === 'invoice' && m.invoice && <p>Предоплата — {money(m.invoice.amount_minor)}</p>}
        </div>
      </article>
    ) : (
      <article key={m.message_id} className={'guest-message' + (m.role === 'guest' ? ' outgoing' : '')}>
        {m.role !== 'guest' && <span className="guest-message-logo"><Logo size={24} /></span>}
        <div className="guest-message-content">
          <small>{m.role === 'guest' ? 'Вы' : 'Студия'}</small>
          <div className="guest-bubble"><p>{m.text}</p>
            {m.offer && state?.status === 'open' && !card?.bookingId && <small className="guest-deadline">Ответьте до {date(m.offer.valid_until, timezone)} ({timezone === 'Europe/Moscow' ? 'МСК' : timezone})</small>}
          </div>
        </div>
      </article>
    ))
    if (key && card?.last === index) {
      const offer = card.offer
      const offerState = offer ? statuses.get(offer.offer_id) : undefined
      items.push(<CheckoutCard key={key} offer={offer} bookingId={card.bookingId}
        timezone={timezone} state={offerState}
        serviceName={offer ? serviceNames[offer.offer_id] : undefined}
        waiting={offer ? queue?.requests.some(r => r.request_id === offerState?.request_id) : false}
        onAccepted={(offerId, bookingId) => {
          scrollBottom()
          setAccepted(previous => ({ ...previous, [offerId]: bookingId }))
          setRefreshKey(k => k + 1)
        }} />)
    }
  })

  return (
    <section className="fs-page guest-chat-page">
      <h1 className="guest-studio-title">{studioName || 'Студия'}</h1>
      <div className="guest-layout">
        <aside className="fs-panel guest-requests-panel">
          <header className="guest-panel-heading"><h2>Мои заявки</h2><span>{queue?.requests.length ?? '—'}</span></header>
          {queue ? <GuestWaitlist queue={queue} chatAvailable={chatAvailable} refresh={() => setRefreshKey(k => k + 1)} />
            : <p className="guest-aside-empty">{queueError || 'Загружаем заявки…'}</p>}
          {queue && queueError && <p className="error" role="alert">{queueError}</p>}
        </aside>
        <div className="fs-panel guest-chat-panel">
          <header className="guest-panel-heading">
            <span className="guest-chat-avatar"><Logo size={26} /></span>
            <h2>Чат со студией</h2>
            <span className={'guest-chat-status' + (chatAvailable && !readError ? ' online' : '')}>
              <i />{readError ? 'Нет связи' : chatAvailable === true ? 'Чат доступен' : chatAvailable === false ? 'Чат недоступен' : 'Подключение…'}
            </span>
          </header>
          <div className="guest-history-wrap">
            <div className="guest-history" ref={history} role="log" tabIndex={0} aria-label="История переписки"
              onScroll={e => {
                const el = e.currentTarget
                pinned.current = el.scrollHeight - el.scrollTop - el.clientHeight < 48
                setAway(!pinned.current)
              }}>
              <div className="guest-history-content" ref={historyContent}>
                {loading && <p className="guest-aside-empty">Загружаем историю…</p>}
                {!loading && !readError && !messages.length && chatAvailable && (
                  <div className="guest-empty-chat"><h3>Когда вам удобно?</h3><p>Напишите, на какое занятие хотите прийти, сколько будет гостей и какой у вас бюджет.</p></div>
                )}
                {items}
              </div>
            </div>
            {away && <button className="guest-scroll-bottom" type="button" aria-label="К последним сообщениям" onClick={scrollBottom}><Icon name="chevronDown" size={20} /></button>}
          </div>
          {readError && <p className="error" role="alert">{readError}</p>}
          {chatAvailable === false && <p className="guest-chat-unavailable">Чат сейчас недоступен. Оставить заявку можно через форму заявок, а забронировать место — через карточку предложения.</p>}
          {chatAvailable === true && <form className="guest-compose" onSubmit={send}>
            <div className="guest-compose-input">
              <textarea id="draft" aria-label="Ваше сообщение" rows={2} placeholder="Напишите сообщение…" value={draft} disabled={sending}
                onChange={e => setDraft(e.target.value)}
                onKeyDown={e => { if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); e.currentTarget.form?.requestSubmit() } }} />
              <button type="submit" disabled={!draft.trim() || sending} aria-label={sending ? 'Отправляем…' : 'Отправить'} title="Отправить">
                <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinejoin="round" aria-hidden="true"><path d="M22 2 7 17M22 2l-5 20-5-10L2 7l20-5Z" /></svg>
              </button>
            </div>
            {sendError && <p className="error" role="alert">{sendError}</p>}
          </form>}
        </div>
      </div>
      <footer className="guest-footer">Работает на <Logo size={18} /><strong>FreeSlot</strong></footer>
    </section>
  )
}
