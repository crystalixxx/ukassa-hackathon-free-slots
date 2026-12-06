import { useEffect, useRef } from 'react'
import { Icon } from './Icon'

interface ConfirmDialogProps {
  manual: boolean
  bookingId: string
  sessionDate: string
  seats: number
  busy: boolean
  onClose: () => void
  onConfirm: () => void
}

export function ConfirmDialog({
  bookingId,
  manual,
  sessionDate,
  seats,
  busy,
  onClose,
  onConfirm,
}: ConfirmDialogProps) {
  const ref = useRef<HTMLDialogElement>(null)

  useEffect(() => {
    const dialog = ref.current
    dialog?.showModal()

    return () => {
      dialog?.close()
    }
  }, [])

  return (
    <dialog
      ref={ref}
      className="fs-dialog"
      aria-labelledby="cancel-dialog-title"
      onCancel={(event) => {
        event.preventDefault()
        if (!busy) onClose()
      }}
      onClick={(event) => {
        if (event.target === event.currentTarget && !busy) {
          onClose()
        }
      }}
    >
      <div className="fs-dialog-content">
        <div className="fs-dialog-top">
          <div className="fs-dialog-icon">
            <Icon name="calendar" size={24} />
          </div>

          <button
            className="fs-icon-button"
            onClick={onClose}
            disabled={busy}
            aria-label="Закрыть"
          >
            <Icon name="close" size={20} />
          </button>
        </div>

        <div className="fs-dialog-heading">
          <h2 id="cancel-dialog-title">
            Отменить бронирование?
          </h2>
          <p>
            {manual ? 'Места вернутся в остаток FreeSlot.' : 'После отмены эти места можно будет выставить в FreeSlot.'}
          </p>
        </div>

        <div className="fs-dialog-details">
          <div>
            <span>Бронирование</span>
            <strong>{bookingId}</strong>
          </div>

          <div>
            <span>Дата занятия</span>
            <strong>{sessionDate}</strong>
          </div>

          <div>
            <span>{manual ? 'Вернётся мест в FreeSlot' : 'Освободится мест в расписании студии'}</span>
            <strong>{seats}</strong>
          </div>
        </div>

        <div className="fs-dialog-actions">
          <button
            className="fs-button"
            onClick={onClose}
            disabled={busy}
            autoFocus
          >
            Назад
          </button>

          <button
            className="fs-button-danger-solid"
            onClick={onConfirm}
            disabled={busy}
          >
            {busy ? 'Отмена...' : 'Отменить запись'}
          </button>
        </div>
      </div>
    </dialog>
  )
}
