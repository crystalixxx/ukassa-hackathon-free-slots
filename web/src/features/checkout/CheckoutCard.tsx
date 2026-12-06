import { randomId } from '../../api/randomId'
import { useGuest } from '../../api/guestContext'
import { useEffect, useRef, useState } from 'react'
import type { components } from '../../api/schema'
import { checked, date, groupAmount, money, problem, type Booking, type Quote } from '../../api/client'

import { Icon } from '../studio/components/Icon'

interface Props {
  offer?: Quote
  bookingId?: string
  state?: components['schemas']['GuestOfferState']
  waiting?: boolean
  timezone: string
  confirmationInChat?: boolean
  serviceName?: string
  onAccepted?: (offerId: string, bookingId: string) => void
}

export function CheckoutCard({ offer, bookingId, state, waiting, timezone, serviceName, onAccepted, confirmationInChat }: Props) {
  const guest = useGuest()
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
    command.current ??= randomId()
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
      onAccepted?.(offer.offer_id, data.booking_id)
    } catch (e) {
      setError(problem(e))
    } finally {
      setBusy(false)
    }
  }
  async function decline() {
    if (!offer || busy) return
    declineKey.current ??= randomId()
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
  const paymentUrl = status?.status === 'AWAITING_PAYMENT' &&
    status.invoice?.state === 'PENDING' && status.invoice.url?.startsWith('https://')
    ? status.invoice.url : undefined
  const deposit = status?.invoice?.amount_minor ?? offer?.deposit_minor
  const confirmed = status?.status === 'CONFIRMED'
  const canceled = status?.status === 'CANCELED'
  const paymentStatus = confirmed ? 'Бронь подтверждена' : canceled ? 'Бронь отменена' :
    status?.invoice?.state === 'REVIEW' ? 'Проверяем платёж' :
    status?.invoice?.state === 'PENDING' ? 'Ожидаем оплату' :
    status?.status === 'AWAITING_PAYMENT' ? 'Готовим счёт' : id ? 'Загружаем бронирование…' : ''

  return (
    <section className="guest-booking" aria-label="Бронирование">
      <header className="guest-booking-heading">
        <h3>{serviceName || (id ? 'Бронирование' : 'Предложение на занятие')}</h3>
        {offer && <p>{date(offer.starts_at, timezone)} · {timezone === 'Europe/Moscow' ? 'МСК' : timezone}</p>}
      </header>
      <div className="guest-booking-body">
        {offer && <>
          <div className="guest-booking-term"><span>Гостей</span><strong>{offer.seats}</strong></div>
          <div className="guest-booking-term"><span>Стоимость за группу</span><strong>{groupAmount(offer.total_minor, offer.seats)}</strong></div>
        </>}
        {deposit !== undefined && <div className="guest-booking-term guest-booking-deposit">
          <span>{confirmed && status?.invoice?.state === 'PAID' ? 'Предоплата внесена' : 'Предоплата'}</span><strong>{deposit === 0 ? 'Без предоплаты' : offer ? groupAmount(deposit, offer.seats) : money(deposit)}</strong>
        </div>}
        {paymentStatus && !(confirmed && confirmationInChat) && <div className={'guest-payment-status' + (confirmed ? ' confirmed' : canceled ? ' canceled' : '')} role="status">
          <Icon name={confirmed ? 'check' : canceled ? 'close' : 'bookings'} size={16} />{paymentStatus}
        </div>}
        {offer && !id && active && !declined && <div className="guest-booking-actions">
          <button onClick={accept} disabled={busy}>{offer.deposit_minor === 0 ? 'Забронировать без предоплаты' : 'Забронировать с предоплатой ' + money(offer.deposit_minor)}</button>
          <button className="decline" type="button" onClick={decline} disabled={busy}>Отклонить дату</button>
        </div>}
        {!id && offerText && <p className="guest-offer-note">{offerText}{waiting && ' Ваша заявка остаётся в очереди.'}</p>}
        {paymentUrl && status?.invoice && <>
          <a className="guest-pay-button" href={paymentUrl} target="_blank" rel="noreferrer"><Icon name="card" size={18} />Оплатить {money(status.invoice.amount_minor)}</a>
          <p className="guest-payment-provider">Оплата через <strong>ЮKassa</strong></p>
        </>}
        {error && <p role="alert" className="error">{error}</p>}
      </div>
    </section>
  )
}
