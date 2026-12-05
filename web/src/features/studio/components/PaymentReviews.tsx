import { useState, type FormEvent } from 'react'
import { checked, date, money, problem, studio, type PaymentReview, type Schedule } from '../../../api/client'

interface Props {
  reviews: PaymentReview[]
  schedule?: Schedule
  timezone?: string
  busy: boolean
  mutate: (run: () => Promise<unknown>) => Promise<void>
}

export function PaymentReviews({ reviews, schedule, timezone, busy, mutate }: Props) {
  const [notice, setNotice] = useState('')
  const [error, setError] = useState('')
  if (reviews.length === 0 && !notice && !error) return null

  async function reconcile(event: FormEvent<HTMLFormElement>, review: PaymentReview) {
    event.preventDefault()
    const invoiceID = String(new FormData(event.currentTarget).get('invoice') ?? '').trim()
    if (busy || !invoiceID) return
    setError('')
    setNotice('')
    try {
      await mutate(async () => {
        const booking = checked(await studio.POST('/studio/bookings/{id}/reconcile-invoice', {
          params: { path: { id: review.booking_id } },
          body: { invoice_id: invoiceID },
        }))
        const status = booking.status === 'CONFIRMED' ? 'Оплата подтверждена.'
          : booking.status === 'CANCELED' ? 'Бронь отменена, места освобождены.'
          : booking.invoice?.state === 'PENDING' ? 'Счёт найден. Ожидаем оплату.'
          : 'Платёж ещё требует сверки.'
        setNotice(`${review.guest_id} · ${status}`)
      })
    } catch (e) {
      setError(problem(e))
    }
  }

  return (
    <section className="fs-panel" aria-label="Сверка предоплат">
      <div className="fs-panel-heading">
        <h2>Сверка предоплат</h2>
      </div>
      {reviews.map(review => {
        const session = schedule?.sessions.find(item => item.session_id === review.session_id)
        return <form className="fs-quota fs-review" key={review.booking_id}
          onSubmit={event => void reconcile(event, review)}>
          <strong>{review.guest_id} · {money(review.amount_minor)}</strong>
          <p>{session ? `${session.service_name} · ${date(session.starts_at, timezone)}` : review.session_id}</p>
          <p>Бронь {review.booking_id}</p>
          <div className="fs-form-row">
            <label>Идентификатор счёта в ЮKassa
              <input key={review.invoice_id ?? ''} name="invoice" maxLength={200} required
                readOnly={Boolean(review.invoice_id)} defaultValue={review.invoice_id} disabled={busy}/>
            </label>
            <button type="submit" className="fs-button" disabled={busy}>Сверить с ЮKassa</button>
          </div>
        </form>
      })}
      {notice && <p className="fs-quota" role="status">{notice}</p>}
      {error && <p className="fs-error" role="alert">{error}</p>}
    </section>
  )
}
