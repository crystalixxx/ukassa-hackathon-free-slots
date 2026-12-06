import { useGuest } from '../../api/guestContext'
import { useLayoutEffect, useEffect, useRef, useState, type FormEvent } from 'react'
import { checked, problem, date, type Message } from '../../api/client'
import type { components } from '../../api/schema'
import { CheckoutCard } from '../checkout/CheckoutCard'
import { GuestWaitlist, budgetText, timeText } from './GuestWaitlist'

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

function isBookingEvent(message: Message) {
  return (
    message.kind === 'invoice' ||
    message.kind === 'confirmation' ||
    (message.kind === 'text' && message.text === 'Места зарезервированы.')
  )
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
    <section className="fs-page chat">
      {selected && (
        <button className="decline thread-back" onClick={() => open('')}>
          ← Мои заявки
        </button>
      )}
      <div className="fs-page-heading">
        <h1>
          {selected === 'archive'
            ? 'Прежняя переписка'
            : thread
              ? serviceName(thread.service_id)
              : selected
                ? 'Заявка'
                : 'Мои заявки'}
        </h1>
        {studioName && <p>{studioName}</p>}
      </div>
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      {!queue && <p>Загружаем заявки…</p>}
      {queue && !selected && (
        <>
          {queue.services.length > 0 ? (
            <NewRequest available={chatAvailable} open={open} />
          ) : (
            <p>Студия ещё не добавила занятия.</p>
          )}
          <div className="thread-list">
            {queue.threads.map((t) => {
              const req = queue.requests.find((r) => r.request_id === t.request_id)
              const offered = queue.offer_states.some(
                (o) => o.request_id === t.request_id && o.status === 'open',
              )
              return (
                <button
                  key={t.request_id}
                  className="fs-panel thread-tile"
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
          </div>
          {archive && (
            <button className="decline" onClick={() => open('archive')}>
              Прежняя переписка
            </button>
          )}
        </>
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
    </section>
  )
}

function NewRequest({
  available,
  open,
}: {
  available?: boolean
  open: (id: string, manual?: boolean) => void
}) {
  const guest = useGuest()
  const [text, setText] = useState('')
  const composer = useRef<HTMLTextAreaElement>(null)
  useLayoutEffect(() => {
    const field = composer.current
    if (!field) return
    field.style.height = 'auto'
    field.style.height = field.scrollHeight + (field.offsetHeight - field.clientHeight) + 'px'
  }, [text, available])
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
    startKey.current ||= crypto.randomUUID()
    try {
      const thread = checked(
        await guest.POST('/guest/request-threads', {
          body: { command_id: startKey.current },
        }),
      )
      let id = thread.request_id
      if (!manual) {
        if (retry.current?.text !== message)
          retry.current = { text: message, id: crypto.randomUUID() }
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
    <form
      className="fs-panel compose"
      onSubmit={(e) => {
        e.preventDefault()
        void start(false)
      }}
    >
      {available !== false && (
        <>
          <label htmlFor="new-request">На какое занятие хотите попасть?</label>
          <textarea
            id="new-request"
            ref={composer}
            onKeyDown={(event) => {
              if (event.key !== 'Enter' || event.shiftKey || event.nativeEvent.isComposing) return
              event.preventDefault()
              event.currentTarget.form?.requestSubmit()
            }}
            rows={2}
            placeholder="Например, хотим вдвоём в пятницу после семи…"
            value={text}
            onChange={(e) => setText(e.target.value)}
            disabled={busy}
          />
        </>
      )}
      <div className="offer-actions">
        {available !== false && (
          <button disabled={busy || !text.trim()}>{busy ? 'Отправляем…' : 'Отправить'}</button>
        )}
        <button
          type="button"
          className={available !== false ? 'decline' : undefined}
          disabled={busy}
          onClick={() => void start(true)}
        >
          Заполнить форму
        </button>
      </div>
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
    </form>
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
  const composer = useRef<HTMLTextAreaElement>(null)
  const bookingCards = new Map<string, string>()
  const confirmations = new Map<string, string>()
  for (const message of messages) {
    if (!message.booking_id || !isBookingEvent(message)) continue
    if (message.kind === 'confirmation') {
      if (!confirmations.has(message.booking_id))
        confirmations.set(message.booking_id, message.message_id)
    } else {
      bookingCards.set(message.booking_id, message.message_id)
    }
  }
  for (const message of messages) {
    const id = message.offer && statusesByOffer.get(message.offer.offer_id)?.booking_id
    if (id) bookingCards.set(id, message.message_id)
  }
  useLayoutEffect(() => {
    const field = composer.current
    if (!field) return
    field.style.height = 'auto'
    field.style.height = field.scrollHeight + (field.offsetHeight - field.clientHeight) + 'px'
  }, [draft, available])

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
          }),
        )
        if (ctrl.signal.aborted) return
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
        if (!ctrl.signal.aborted) setReadError(problem(e))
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
      retry.current = { signature, id: crypto.randomUUID() }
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
  function submit(e: FormEvent) {
    e.preventDefault()
    void send(draft)
  }
  const lastText = messages.filter((m) => m.role === 'agent').at(-1)?.message_id
  return (
    <div className="fs-panel">
      <div ref={history} className="messages" role="log" aria-label="Переписка по заявке">
        {id === 'archive' && <p>Здесь сохранены сообщения из прежнего общего чата.</p>}
        {thread && <strong>{statuses[thread.status]}</strong>}
        {!messages.length && available && thread?.status === 'draft' && (
          <p>
            {thread.service_id
              ? 'Сколько гостей придёт, когда вам удобно и какой бюджет подходит?'
              : 'На какое занятие хотите попасть?'}
          </p>
        )}
        {messages.map((m) => {
          const offer = m.offer ? statusesByOffer.get(m.offer.offer_id) : undefined
          const name = queue.services.find((s) => s.service_id === offer?.service_id)?.name
          const lifecycle = isBookingEvent(m)
          const confirmed = m.kind === 'confirmation'
          if (
            m.booking_id &&
            lifecycle &&
            (confirmed ? confirmations : bookingCards).get(m.booking_id) !== m.message_id
          )
            return null
          const cardBookingId = m.booking_id ?? offer?.booking_id
          return (
            <article
              key={m.message_id}
              id={'chat-message-' + m.message_id}
              tabIndex={-1}
              className={
                'bubble ' +
                (m.role === 'guest' ? 'outgoing' : confirmed ? 'booking-confirmation' : '')
              }
            >
              <small>{m.role === 'guest' ? 'Вы' : 'Студия'}</small>
              {confirmed ? (
                <strong>Бронь подтверждена</strong>
              ) : (
                !(m.booking_id && lifecycle) && <p>{m.text}</p>
              )}
              {m.offer && (
                <strong>
                  {name ?? queue.services.find((s) => s.service_id === thread?.service_id)?.name}
                </strong>
              )}
              {m.offer && offer?.status === 'open' && (
                <small>Ответьте до {date(m.offer.valid_until, queue.timezone)}</small>
              )}
              {(m.offer ||
                (m.booking_id &&
                  (!lifecycle || bookingCards.get(m.booking_id) === m.message_id))) && (
                <CheckoutCard
                  offer={m.offer}
                  bookingId={m.booking_id}
                  timezone={queue.timezone}
                  confirmationInChat={!!cardBookingId && confirmations.has(cardBookingId)}
                  state={offer}
                  waiting={thread?.status === 'waiting'}
                />
              )}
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
            </article>
          )
        })}
      </div>
      {notice && (
        <aside className="chat-notice" aria-label="Уведомление чата">
          <div role="status">{notifications[notice.kind]}</div>
          <button
            type="button"
            onClick={() => {
              const target = document.getElementById(
                'chat-message-' +
                  ((notice.kind !== 'confirmation' &&
                    notice.booking_id &&
                    bookingCards.get(notice.booking_id)) ||
                    notice.message_id),
              )
              target?.focus({ preventScroll: true })
              target?.scrollIntoView({ block: 'nearest' })
              setNotice(undefined)
            }}
          >
            Показать в чате
          </button>
          <button
            type="button"
            className="decline"
            aria-label="Закрыть уведомление"
            onClick={() => setNotice(undefined)}
          >
            ×
          </button>
        </aside>
      )}
      {readError && (
        <p className="error" role="alert">
          {readError}
        </p>
      )}
      {thread && (
        <GuestWaitlist
          queue={queue}
          thread={thread}
          manual={manual}
          chatAvailable={available}
          refresh={refresh}
        />
      )}
      {thread && available && thread.status !== 'closed' && (
        <form className="compose" onSubmit={submit}>
          <label htmlFor="draft">Ваше сообщение</label>
          <textarea
            id="draft"
            ref={composer}
            onKeyDown={(event) => {
              if (event.key !== 'Enter' || event.shiftKey || event.nativeEvent.isComposing) return
              event.preventDefault()
              event.currentTarget.form?.requestSubmit()
            }}
            rows={2}
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            disabled={busy}
          />
          <button disabled={!draft.trim() || busy}>{busy ? 'Отправляем…' : 'Отправить'}</button>
        </form>
      )}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
    </div>
  )
}
