import { randomId } from '../../api/randomId'
import { useGuest } from '../../api/guestContext'
import { useLayoutEffect, useEffect, useRef, useState, type ReactNode } from 'react'
import { checked, problem, date, money, type Message } from '../../api/client'
import type { components } from '../../api/schema'
import { CheckoutCard } from '../checkout/CheckoutCard'
import { GuestWaitlist, budgetText, timeText } from './GuestWaitlist'

import { Icon } from '../studio/components/Icon'
import { Logo } from '../studio/components/Logo'

const notifications: Partial<Record<Message['kind'], string>> = {
  offer: 'Освободились места',
  invoice: 'Счёт на предоплату готов',
  confirmation: 'Бронь подтверждена',
}

function historyKey(message: Message) {
  if (message.offer) return 'offer:' + message.offer.offer_id + ':' + message.offer.version
  if (message.booking_id && message.kind === 'confirmation')
    return 'confirmation:' + message.booking_id
  return 'message:' + message.message_id
}

type Queue = components['schemas']['GuestWaitlist']
type Thread = components['schemas']['RequestThread']
const statuses = {
  draft: 'Черновик',
  waiting: 'В очереди',
  held: 'Места зарезервированы',
  confirmed: 'Бронь подтверждена',
  closed: 'Заявка закрыта',
}
const selectedRequest = () => new URL(location.href).searchParams.get('request') ?? ''

export function Chat({ studioName }: { timezone?: string; studioName?: string }) {
  const guest = useGuest()
  const [queue, setQueue] = useState<Queue>()
  const [selected, setSelected] = useState(selectedRequest)
  const [refreshKey, setRefreshKey] = useState(0)
  const [error, setError] = useState('')
  const [locating, setLocating] = useState(false)
  const [chatAvailable, setChatAvailable] = useState<boolean>()
  const [manualRequest, setManualRequest] = useState('')
  const [archive, setArchive] = useState(false)
  useEffect(() => {
    const back = () => {
      setSelected(selectedRequest())
      setManualRequest('')
    }
    window.addEventListener('popstate', back)
    return () => window.removeEventListener('popstate', back)
  }, [])
  useEffect(() => {
    const ctrl = new AbortController()
    void guest
      .GET('/guest/messages', { params: { query: { request_id: 'archive' } }, signal: ctrl.signal })
      .then((result) => {
        if (!ctrl.signal.aborted && result.data) {
          setArchive(Boolean(result.data.messages.length))
          setChatAvailable(result.data.chat_available)
        }
      })
      .catch(() => {})
    return () => ctrl.abort()
  }, [])
  useEffect(() => {
    const ctrl = new AbortController()
    let timer: ReturnType<typeof setTimeout>
    async function read() {
      try {
        const data = checked(await guest.GET('/guest/wait-requests', { signal: ctrl.signal }))
        if (!ctrl.signal.aborted) {
          setQueue(data)
          setLocating(false)
          setError('')
        }
      } catch (e) {
        if (!ctrl.signal.aborted) setError(problem(e))
      }
      if (!ctrl.signal.aborted) timer = setTimeout(read, 2500)
    }
    void read()
    return () => {
      ctrl.abort()
      clearTimeout(timer)
    }
  }, [refreshKey])
  function open(id: string, manual = false) {
    const url = new URL(location.href)
    if (id) url.searchParams.set('request', id)
    else url.searchParams.delete('request')
    window.history.pushState(null, '', url)
    setLocating(Boolean(id && id !== 'archive' && !queue?.threads.some((t) => t.request_id === id)))
    setSelected(id)
    setManualRequest(manual ? id : '')
    setRefreshKey((n) => n + 1)
  }
  const thread = queue?.threads.find((t) => t.request_id === selected)
  const serviceName = (id: string) =>
    queue?.services.find((s) => s.service_id === id)?.name ?? (id || 'Новая заявка')
  return (
    <section className="fs-page chat guest-chat-page">
      {selected && (
        <button className="decline thread-back" onClick={() => open('')}>
          ← Мои заявки
        </button>
      )}
      <div className="fs-page-heading">
        <h1 className="guest-studio-title">
          {selected === 'archive'
            ? 'Прежняя переписка'
            : thread
              ? serviceName(thread.service_id)
              : selected
                ? 'Заявка'
                : studioName || 'Студия'}
        </h1>
        {selected && studioName && <p>{studioName}</p>}
      </div>
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      {!queue && <p>Загружаем заявки…</p>}
      {queue && !selected && (
        <NewRequest available={chatAvailable} open={open} count={queue.threads.length} hasServices={queue.services.length > 0}>
          <div className="thread-list">
            {queue.threads.map((t) => {
              const req = queue.requests.find((r) => r.request_id === t.request_id)
              const offered = queue.offer_states.some(
                (o) => o.request_id === t.request_id && o.status === 'open',
              )
              return (
                <button
                  key={t.request_id}
                  className="thread-tile"
                  onClick={() => open(t.request_id)}
                >
                  <strong>{serviceName(t.service_id)}</strong>
                  <span>{offered ? 'Есть предложение' : statuses[t.status]}</span>
                  {req && (
                    <small>
                      Гостей: {req.preferences.group_size} · {budgetText(req.preferences)} ·{' '}
                      {req.preferences.windows.map(timeText).join(' / ')}
                    </small>
                  )}
                </button>
              )
            })}
            {!queue.threads.length && <p>Заявок пока нет.</p>}
          </div>
          {archive && (
            <button className="decline" onClick={() => open('archive')}>
              Прежняя переписка
            </button>
          )}
        </NewRequest>
      )}
      {queue && selected && (thread || selected === 'archive') && (
        <Conversation
          key={selected}
          queue={queue}
          thread={thread}
          id={selected}
          manual={manualRequest === selected}
          open={open}
          refresh={() => setRefreshKey((n) => n + 1)}
        />
      )}
      {queue && selected && !thread && selected !== 'archive' && (
        <p>{locating ? 'Открываем заявку…' : 'Заявка не найдена в этом кабинете.'}</p>
      )}
      <footer className="guest-footer">Работает на <Logo size={18} /><strong>FreeSlot</strong></footer>
    </section>
  )
}

function ChatHeader({ available, readError }: { available?: boolean; readError?: string }) {
  return (
    <header className="guest-panel-heading">
      <span className="guest-chat-avatar"><Logo size={26} /></span>
      <h2>Чат со студией</h2>
      <span className={'guest-chat-status' + (available && !readError ? ' online' : '')}>
        <i />{readError ? 'Нет связи' : available === true ? 'Чат доступен' : available === false ? 'Чат недоступен' : 'Подключение…'}
      </span>
    </header>
  )
}

function MessageComposer({ id, text, busy, onChange, onSend }: {
  id: string
  text: string
  busy: boolean
  onChange: (text: string) => void
  onSend: () => void
}) {
  const composer = useRef<HTMLTextAreaElement>(null)
  useLayoutEffect(() => {
    const field = composer.current
    if (!field) return
    field.style.height = 'auto'
    field.style.height = field.scrollHeight + (field.offsetHeight - field.clientHeight) + 'px'
  }, [text])
  return (
    <form className="guest-compose" onSubmit={(event) => { event.preventDefault(); onSend() }}>
      <div className="guest-compose-input">
        <textarea ref={composer} id={id} aria-label="Ваше сообщение" rows={2} placeholder="Напишите сообщение…"
          value={text} disabled={busy} onChange={(event) => onChange(event.target.value)}
          onKeyDown={(event) => {
            if (event.key !== 'Enter' || event.shiftKey || event.nativeEvent.isComposing) return
            event.preventDefault()
            event.currentTarget.form?.requestSubmit()
          }} />
        <button type="submit" disabled={!text.trim() || busy} aria-label={busy ? 'Отправляем…' : 'Отправить'} title="Отправить">
          <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinejoin="round" aria-hidden="true"><path d="M22 2 7 17M22 2l-5 20-5-10L2 7l20-5Z" /></svg>
        </button>
      </div>
    </form>
  )
}

function NewRequest({ available, open, count, hasServices, children }: {
  available?: boolean
  open: (id: string, manual?: boolean) => void
  count: number
  hasServices: boolean
  children: ReactNode
}) {
  const guest = useGuest()
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const startKey = useRef('')
  const retry = useRef<{ text: string; id: string } | undefined>(undefined)
  const mounted = useRef(false)
  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])

  async function start(manual: boolean) {
    const message = text.trim()
    if (busy || (!manual && !message)) return
    setBusy(true)
    setError('')
    startKey.current ||= randomId()
    try {
      const thread = checked(
        await guest.POST('/guest/request-threads', {
          body: { command_id: startKey.current },
        }),
      )
      let id = thread.request_id
      if (!manual) {
        if (retry.current?.text !== message)
          retry.current = { text: message, id: randomId() }
        const result = checked(
          await guest.POST('/guest/messages', {
            body: { message_id: retry.current.id, request_id: id, text: message },
          }),
        )
        id = result.request_id || id
      }
      if (mounted.current) open(id, manual)
    } catch (e) {
      if (mounted.current) setError(problem(e))
    } finally {
      if (mounted.current) setBusy(false)
    }
  }

  return (
    <div className={'guest-layout guest-entry' + (available === false || !hasServices ? ' guest-entry-form' : '')}>
      <aside className="fs-panel guest-requests-panel">
        <header className="guest-panel-heading"><h2>Мои заявки</h2><span>{count}</span></header>
        <div className="guest-queue">
          {children}
          {hasServices && <button type="button" className="decline" disabled={busy} onClick={() => void start(true)}>Заполнить форму</button>}
        </div>
      </aside>
      <div className="fs-panel guest-chat-panel">
        <ChatHeader available={available} />
        <div className="guest-history-wrap">
          <div className="guest-history-content">
            <div className="guest-empty-chat">
              {hasServices ? (
                <>
                  <h3>{available === false ? 'Чат сейчас недоступен' : 'Когда вам удобно?'}</h3>
                  <p>{available === false ? 'Заполните форму заявки, пока чат недоступен.' : 'Напишите, на какое занятие хотите прийти, сколько будет гостей и какой у вас бюджет.'}</p>
                </>
              ) : <p>Студия ещё не добавила занятия.</p>}
            </div>
            {busy && <p role="status">Открываем заявку…</p>}
          </div>
        </div>
        {hasServices && available !== false && (
          <MessageComposer id="new-request" text={text} busy={busy} onChange={setText} onSend={() => void start(false)} />
        )}
        {error && <p className="error" role="alert">{error}</p>}
      </div>
    </div>
  )
}

function Conversation({
  queue,
  thread,
  manual,
  id,
  open,
  refresh,
}: {
  queue: Queue
  thread?: Thread
  manual: boolean
  id: string
  open: (id: string) => void
  refresh: () => void
}) {
  const guest = useGuest()
  const [messages, setMessages] = useState<Message[]>([])
  const [available, setAvailable] = useState<boolean>()
  const [draft, setDraft] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [readError, setReadError] = useState('')
  const [reload, setReload] = useState(0)
  const statusesByOffer = new Map(queue.offer_states.map((o) => [o.offer_id, o]))
  const [notice, setNotice] = useState<Message>()
  const [loading, setLoading] = useState(true)
  const history = useRef<HTMLDivElement>(null)
  const historyContent = useRef<HTMLDivElement>(null)
  const pinned = useRef(true)
  const [away, setAway] = useState(false)
  const [accepted, setAccepted] = useState<Record<string, string>>({})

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
  }, [messages, loading, available, readError, error, queue, accepted])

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
    if (!notice) return
    const timer = setTimeout(() => setNotice(undefined), 10000)
    return () => clearTimeout(timer)
  }, [notice])

  const retry = useRef<{ signature: string; id: string } | undefined>(undefined)
  useEffect(() => {
    const ctrl = new AbortController()
    let timer: ReturnType<typeof setTimeout>
    let after = ''
    let caughtUp = false
    const seen = new Set<string>()
    async function read() {
      try {
        const page = checked(
          await guest.GET('/guest/messages', {
            params: { query: { request_id: id, after: after || undefined } },
            signal: ctrl.signal,
            cache: 'no-store',
          }),
        )
        if (ctrl.signal.aborted) return
        setLoading(false)
        if (page.messages.length) {
          const fresh = page.messages.filter((message) => {
            const key = historyKey(message)
            if (seen.has(key)) return false
            seen.add(key)
            return true
          })
          if (fresh.length)
            setMessages((previous) => {
              const known = new Set(previous.map(historyKey))
              const added = fresh.filter((message) => !known.has(historyKey(message)))
              return added.length ? [...previous, ...added] : previous
            })
          if (caughtUp) {
            const newest = [...fresh].reverse().find((message) => notifications[message.kind])
            if (newest) setNotice(newest)
          }
        }
        if (page.messages.length < 100) caughtUp = true
        after = page.next_cursor || after
        setAvailable(page.chat_available)
        setReadError('')
        if (page.messages.length === 100) {
          timer = setTimeout(read, 0)
          return
        }
      } catch (e) {
        if (!ctrl.signal.aborted) {
          setLoading(false)
          setReadError(problem(e))
        }
      }
      if (!ctrl.signal.aborted) timer = setTimeout(read, 1800)
    }
    void read()
    return () => {
      ctrl.abort()
      clearTimeout(timer)
    }
  }, [id, reload])
  const mounted = useRef(false)
  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])
  async function send(text: string, choice?: 'add' | 'replace', replyTo?: string) {
    if (!text.trim() || busy) return
    const signature = JSON.stringify([text, choice, replyTo])
    if (retry.current?.signature !== signature)
      retry.current = { signature, id: randomId() }
    setBusy(true)
    setError('')
    try {
      const result = checked(
        await guest.POST('/guest/messages', {
          body: {
            message_id: retry.current.id,
            request_id: id,
            text: text.trim(),
            choice,
            in_reply_to: replyTo,
          },
        }),
      )
      if (!mounted.current) return
      retry.current = undefined
      scrollBottom()
      setDraft('')
      refresh()
      if (result.request_id && result.request_id !== id) open(result.request_id)
      else setReload((n) => n + 1)
    } catch (e) {
      setError(problem(e))
    } finally {
      setBusy(false)
    }
  }
  const lastText = messages.filter((m) => m.role === 'agent').at(-1)?.message_id
  // Keep the entire conversation, but render one live checkout per offer/booking.
  // The key stays tied to the offer when a booking is accepted and events arrive.
  const bookingByOffer = new Map(Object.entries(accepted))
  for (const state of queue.offer_states) {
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

  const confirmations = new Set(messages.filter(m => m.kind === 'confirmation' && m.booking_id).map(m => m.booking_id))
  const items: ReactNode[] = []
  messages.forEach((m, index) => {
    const key = cardKey(m)
    const card = key ? cards.get(key) : undefined
    const event = m.kind === 'invoice' || m.kind === 'confirmation' ||
      (m.role !== 'guest' && !!m.booking_id && m.text === 'Места зарезервированы.')
    const state = m.offer ? statusesByOffer.get(m.offer.offer_id) : undefined
    items.push(event ? (
      <article key={m.message_id} id={'chat-message-' + m.message_id} tabIndex={-1} className="guest-event">
        <span className={'guest-event-icon' + (m.kind === 'invoice' ? ' invoice' : '')}>
          <Icon name={m.kind === 'invoice' ? 'bookings' : 'check'} size={17} />
        </span>
        <div><strong>{m.text}</strong>
          {m.kind === 'invoice' && m.invoice && <p>Предоплата — {money(m.invoice.amount_minor)}</p>}
        </div>
      </article>
    ) : (
      <article key={m.message_id} id={'chat-message-' + m.message_id} tabIndex={-1} className={'guest-message' + (m.role === 'guest' ? ' outgoing' : '')}>
        {m.role !== 'guest' && <span className="guest-message-logo"><Logo size={24} /></span>}
        <div className="guest-message-content">
          <small>{m.role === 'guest' ? 'Вы' : 'Студия'}</small>
          <div className="guest-bubble"><p>{m.text}</p>
            {m.offer && state?.status === 'open' && !card?.bookingId && <small className="guest-deadline">Ответьте до {date(m.offer.valid_until, queue.timezone)} ({queue.timezone === 'Europe/Moscow' ? 'МСК' : queue.timezone})</small>}
          </div>
              {m.suggested_service_id && lastText === m.message_id && thread && (
                <div className="offer-actions">
                  <button
                    disabled={busy}
                    onClick={() => void send('Оставить оба', 'add', m.message_id)}
                  >
                    {['waiting', 'draft'].includes(thread.status)
                      ? 'Оставить оба'
                      : 'Открыть заявку'}
                  </button>
                  {['waiting', 'draft'].includes(thread.status) && (
                    <button
                      disabled={busy}
                      className="decline"
                      onClick={() => void send('Заменить текущую', 'replace', m.message_id)}
                    >
                      Заменить «
                      {queue.services.find((s) => s.service_id === thread.service_id)?.name}»
                    </button>
                  )}
                </div>
              )}
              {m.target_request_id && m.target_request_id !== id && m.role === 'agent' && (
                <button className="decline" onClick={() => open(m.target_request_id!)}>
                  Открыть заявку
                </button>
              )}
        </div>
      </article>
    ))
    if (key && card?.last === index) {
      const offer = card.offer
      const offerState = offer ? statusesByOffer.get(offer.offer_id) : undefined
      items.push(<CheckoutCard key={key} offer={offer} bookingId={card.bookingId}
        timezone={queue.timezone} state={offerState}
        confirmationInChat={!!card.bookingId && confirmations.has(card.bookingId)}
        serviceName={queue.services.find(s => s.service_id === (offerState?.service_id ?? thread?.service_id))?.name}
        waiting={thread?.status === 'waiting'}
        onAccepted={(offerId, bookingId) => {
          scrollBottom()
          setAccepted(previous => ({ ...previous, [offerId]: bookingId }))
          refresh()
        }} />)
    }
  })

  return (
    <div className="guest-layout">
        <aside className="fs-panel guest-requests-panel">
          <header className="guest-panel-heading"><h2>{thread ? 'Моя заявка' : 'Архив'}</h2></header>
          {thread ? <>
            {(thread.status !== 'waiting' && thread.status !== 'draft') && <p className="guest-aside-empty">{statuses[thread.status]}</p>}
            <GuestWaitlist queue={queue} thread={thread} manual={manual} chatAvailable={available} refresh={refresh} />
          </> : <p className="guest-aside-empty">Здесь сохранены сообщения из прежнего общего чата.</p>}
        </aside>
        <div className="fs-panel guest-chat-panel">
          <ChatHeader available={available} readError={readError} />
          <div className="guest-history-wrap">
            <div className="guest-history" ref={history} role="log" tabIndex={0} aria-label="История переписки"
              onScroll={e => {
                const el = e.currentTarget
                pinned.current = el.scrollHeight - el.scrollTop - el.clientHeight < 48
                setAway(!pinned.current)
              }}>
              <div className="guest-history-content" ref={historyContent}>
                {loading && <p className="guest-aside-empty">Загружаем историю…</p>}
                {!loading && !readError && !messages.length && available && thread?.status === 'draft' && (
                  <div className="guest-empty-chat"><h3>Когда вам удобно?</h3><p>Напишите, на какое занятие хотите прийти, сколько будет гостей и какой у вас бюджет.</p></div>
                )}
                {items}
              </div>
            </div>
            {away && <button className="guest-scroll-bottom" type="button" aria-label="К последним сообщениям" onClick={scrollBottom}><Icon name="chevronDown" size={20} /></button>}
          </div>
          {notice && <aside className="chat-notice" aria-label="Уведомление чата">
            <div role="status">{notifications[notice.kind]}</div>
            <button type="button" onClick={() => {
              const key = cardKey(notice)
              const card = key ? cards.get(key) : undefined
              const targetId = notice.kind !== 'confirmation' && card ? messages[card.last].message_id : notice.message_id
              const target = document.getElementById('chat-message-' + targetId)
              const el = history.current
              if (target && el) {
                target.focus({ preventScroll: true })
                el.scrollTop += target.getBoundingClientRect().top - el.getBoundingClientRect().top
                pinned.current = el.scrollHeight - el.scrollTop - el.clientHeight < 48
                setAway(!pinned.current)
              }
              setNotice(undefined)
            }}>Показать в чате</button>
            <button type="button" className="decline" aria-label="Закрыть уведомление" onClick={() => setNotice(undefined)}>×</button>
          </aside>}
          {readError && <p className="error" role="alert">{readError}</p>}
          {thread && available === false && <p className="guest-chat-unavailable">Чат сейчас недоступен. Оставить заявку можно через форму заявок, а забронировать место — через карточку предложения.</p>}
          {thread && thread.status !== 'closed' && available === true && (
            <MessageComposer id="draft" text={draft} busy={busy} onChange={setDraft} onSend={() => void send(draft)} />
          )}
          {error && <p className="error" role="alert">{error}</p>}
        </div>
      </div>
  )
}
