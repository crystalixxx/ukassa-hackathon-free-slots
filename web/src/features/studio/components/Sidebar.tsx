
import { Icon, type IconName } from './Icon'
import { Logo } from './Logo'

export type StudioPage = 'overview' | 'schedule'

interface NavItem {
  id: string
  label: string
  icon: IconName
  available: boolean
}

const navigation: NavItem[] = [
  { id: 'overview', label: 'Обзор', icon: 'overview', available: true },
  { id: 'schedule', label: 'Расписание', icon: 'calendar', available: true },
  { id: 'waitlist', label: 'Лист ожидания', icon: 'waitlist', available: false },
  { id: 'bookings', label: 'Бронирования', icon: 'bookings', available: false },
  { id: 'analytics', label: 'Аналитика', icon: 'analytics', available: false },
  { id: 'services', label: 'Услуги', icon: 'services', available: false },
  { id: 'settings', label: 'Настройки', icon: 'settings', available: false },
]

interface SidebarProps {
  page: StudioPage
  onNavigate: (page: StudioPage) => void
}

export function Sidebar({ page, onNavigate }: SidebarProps) {
  return (
    <aside className="fs-sidebar">
      <a
        href="/studio"
        className="fs-brand"
        aria-label="Свободное место"
      >
        <Logo />
        <span>Свободное место</span>
      </a>

      <div className="fs-workspace">
        <div className="fs-workspace-icon">
          <Icon name="store" size={19} />
        </div>

        <div className="fs-workspace-info">
          <strong>Демостудия</strong>
          <span>Кабинет студии</span>
        </div>
      </div>

      <div className="fs-nav-label">Управление</div>

      <nav className="fs-navigation" aria-label="Кабинет студии">
        {navigation.map((item) => (
          <button
            key={item.id}
            type="button"
            className={`fs-nav-item ${
              page === item.id ? 'is-active' : ''
            }`}
            disabled={!item.available}
            title={!item.available ? 'Пока недоступно' : undefined}
            aria-current={page === item.id ? 'page' : undefined}
            onClick={() => onNavigate(item.id as StudioPage)}
          >
            <Icon name={item.icon} size={19} />
            <span>{item.label}</span>
          </button>
        ))}
      </nav>

      <div className="fs-sidebar-bottom">
        <a href="/" className="fs-nav-item">
          <Icon name="chat" size={19} />
          <span>Чат гостя</span>
          <Icon name="external" size={14} />
        </a>

        <div className="fs-profile">
          <div className="fs-avatar">А</div>
          <div className="fs-profile-info">
            <strong>Администратор</strong>
            <span>Кабинет студии</span>
          </div>
        </div>
      </div>
    </aside>
  )
}
