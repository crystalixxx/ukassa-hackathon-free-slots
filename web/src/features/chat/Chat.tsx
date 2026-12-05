import { useEffect, useRef, useState, type FormEvent } from 'react'
import { guest, checked, problem, date, type Message } from '../../api/client'
import { CheckoutCard } from '../checkout/CheckoutCard'

export function Chat() {
  const [messages, setMessages] = useState<Message[]>([])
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
    <section className="chat">
      <h1>Чат гостя</h1>
      <div className="sheet">
        <div className="sheet-head">
          <h2>Переписка со студией</h2>
        </div>
        <div className="messages" role="log" aria-label="История переписки">
          {loading && <p>Загружаем историю…</p>}
          {!loading && !readError && !messages.length && (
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
              <p style={{ whiteSpace: 'pre-wrap' }}>{m.text}</p>
              {m.offer && <small>Ответьте до {date(m.offer.valid_until)} МСК</small>}
              {(m.offer || m.booking_id) && (
                <CheckoutCard offer={m.offer} bookingId={m.booking_id} />
              )}
            </article>
          ))}
        </div>
        {readError && (
          <p className="error" role="alert">
            {readError}
          </p>
        )}
        <form className="compose" onSubmit={send}>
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
        </form>
      </div>
    </section>
  )
}
