import { useEffect, useRef, useState } from 'react'
import { Icon } from '../studio/components/Icon'
import type { components } from '../../api/schema'
import { guest, checked, date, money, problem, type Booking, type Quote } from '../../api/client'

interface Props {
  offer?: Quote
  bookingId?: string
  state?: components['schemas']['GuestOfferState']
  waiting?: boolean
  timezone: string
}

export function CheckoutCard({ offer, bookingId, state, waiting, timezone }: Props) {
  const [acceptedId, setId] = useState<string>()
  const id = bookingId ?? acceptedId ?? state?.booking_id
  const active = state?.status === 'open'
  const [status, setStatus] = useState<Booking>()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const command = useRef<string | null>(null)
  const declineKey = useRef<string | null>(null)
  const [declined, setDeclined] = useState(false)
  const statusText = {
    expired: 'Срок предложения истёк.', declined: 'Дата отклонена.',
    replaced: 'Вы выбрали другой вариант.', stale: 'Места или условия этого предложения изменились.',
    left: 'Вы вышли из очереди.', payment_unavailable: 'Студия временно не принимает предоплату за это занятие.',
    open: '', held: '', confirmed: '', released: 'Резерв снят.',
  }
  const offerText = state?.status === 'open' && declined ? statusText.declined : state ? statusText[state.status] : ''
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
  async function decline() {
    if (!offer || busy) return
    declineKey.current ??= crypto.randomUUID()
    setBusy(true)
    setError('')
    try {
      checked(await guest.POST('/guest/offers/{id}/decline', {
        params: { path: { id: offer.offer_id } },
        body: { command_id: declineKey.current, expected_version: offer.version },
      }))
      setDeclined(true)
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
          <div className="offer-heading"><Icon name="calendar" size={17} /> Предложение на занятие</div>
          <strong className="offer-date">{date(offer.starts_at, timezone)}</strong>
          <small>{timezone}</small>
          <div className="offer-terms">
            <div><span>Количество мест</span><strong>{offer.seats}</strong></div>
            <div><span>За всю группу</span><strong>{money(offer.total_minor)}</strong></div>
          </div>
          <p className="offer-deposit">{offer.deposit_minor === 0 ? 'Без предоплаты' : `Предоплата: ${money(offer.deposit_minor)}`}</p>
          {!id && active && !declined && (<div className="offer-actions">
            <button onClick={accept} disabled={busy}>
              {offer.deposit_minor === 0 ? 'Забронировать без предоплаты' : `Забронировать за ${money(offer.deposit_minor)} предоплаты`}
            </button>
            <button className="decline" type="button" onClick={decline} disabled={busy}>Отклонить дату</button>
          </div>)}
          {!id && offerText && <p>{offerText}{waiting && ' Ваша заявка остаётся в очереди.'}</p>}
        </>
      )}
      {status && (
        <p className={'offer-status' + (status.status === 'CONFIRMED' ? ' is-confirmed' : status.status === 'CANCELED' ? ' is-canceled' : '')}>
          <Icon name={status.status === 'CONFIRMED' ? 'check' : status.status === 'CANCELED' ? 'close' : 'card'} size={17} />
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
          <a className="offer-pay" href={status.invoice.url} target="_blank" rel="noreferrer">
            <Icon name="card" size={17} /> Оплатить {money(status.invoice.amount_minor)}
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
