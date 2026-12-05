
import { Icon } from './Icon'
import type { StudioPage } from './Sidebar'

interface HeaderProps {
  page: StudioPage
  busy: boolean
  onRefresh: () => void
}

const titles: Record<StudioPage, string> = {
  overview: 'Обзор',
  schedule: 'Расписание',
  waitlist: 'Лист ожидания',
  onboarding: 'Подключение',
}

export function Header({ page, busy, onRefresh }: HeaderProps) {
  return (
    <header className="fs-header">
      <div className="fs-breadcrumb">
        <span>Кабинет студии</span>
        <Icon name="chevron" size={14} />
        <strong>{titles[page]}</strong>
      </div>

      <div className="fs-header-actions">
        <button
          type="button"
          className="fs-button"
          onClick={onRefresh}
          disabled={busy}
        >
          <Icon
            name="refresh"
            size={16}
            className={busy ? 'fs-spinning' : undefined}
          />
          {busy ? 'Обновление…' : 'Обновить'}
        </button>
      </div>
    </header>
  )
}
