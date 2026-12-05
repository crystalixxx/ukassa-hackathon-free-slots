import { useEffect, useRef, useState } from 'react'
import { guest, checked, date, money, problem, type Booking, type Quote } from '../../api/client'

export function CheckoutCard({ offer, bookingId }: { offer?: Quote; bookingId?: string }) {
  const [id, setId] = useState(bookingId)
  const [status, setStatus] = useState<Booking>()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const command = useRef<string | null>(null)
  useEffect(() => {
    if (!id) return
    const controller = new AbortController()
    let timer: ReturnType<typeof setTimeout>
    async function refresh() {
      try {
        const data = checked(
          await guest.GET('/guest/bookings/{id}', {
            params: { path: { id: id! } },
            signal: controller.signal,
          }),
        )
        if (controller.signal.aborted) return
        setStatus(data)
        setError('')
        if (data.status !== 'AWAITING_PAYMENT') return
      } catch (e) {
        if (!controller.signal.aborted) setError(problem(e))
      }
      if (!controller.signal.aborted) timer = setTimeout(refresh, 3000)
    }
    void refresh()
    return () => {
      controller.abort()
      clearTimeout(timer)
    }
  }, [id])
  async function accept() {
    if (!offer || busy) return
    command.current ??= crypto.randomUUID()
    setBusy(true)
    setError('')
    try {
      const data = checked(
        await guest.POST('/guest/offers/{id}/accept', {
          params: { path: { id: offer.offer_id } },
          body: { command_id: command.current, expected_version: offer.version },
        }),
      )
      setStatus(data)
      setId(data.booking_id)
    } catch (e) {
      setError(problem(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className="offer">
      {offer && (
        <>
          <strong>{date(offer.starts_at)} МСК</strong>
          <p>
            Мест: {offer.seats} · {money(offer.total_minor)} за группу
          </p>
          {!id && (
            <button onClick={accept} disabled={busy}>
              Забронировать за {money(offer.deposit_minor)} предоплаты
            </button>
          )}
        </>
      )}
      {status && (
        <p>
          {status.status === 'CONFIRMED'
            ? 'Бронь подтверждена'
            : status.status === 'CANCELED'
              ? 'Бронь отменена'
              : status.invoice?.state === 'REVIEW'
                ? 'Проверяем платёж'
                : 'Ожидаем оплату'}
        </p>
      )}
      {status?.status === 'AWAITING_PAYMENT' &&
        status.invoice?.state === 'PENDING' &&
        status.invoice.url?.startsWith('https://') && (
          <a href={status.invoice.url} target="_blank" rel="noreferrer">
            Оплатить {money(status.invoice.amount_minor)}
          </a>
        )}
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
    </div>
  )
}
