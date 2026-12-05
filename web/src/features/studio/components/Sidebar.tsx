
import { Icon, type IconName } from './Icon'
import { Logo } from './Logo'

export type StudioPage =
  | 'overview'
  | 'schedule'
  | 'waitlist'
  | 'onboarding'

interface NavItem {
  id: StudioPage
  label: string
  icon: IconName
}

const navigation: NavItem[] = [
  {
    id: 'overview',
    label: 'Обзор',
    icon: 'overview',
  },
  {
    id: 'schedule',
    label: 'Расписание',
    icon: 'calendar',
  },
  {
    id: 'waitlist',
    label: 'Лист ожидания',
    icon: 'waitlist',
  },
  { id: 'onboarding', label: 'Подключение', icon: 'store' },
]

interface SidebarProps {
  studioName?: string
  guestChatAvailable: boolean
  page: StudioPage
  onNavigate: (page: StudioPage) => void
}

export function Sidebar({ page, studioName, guestChatAvailable, onNavigate }: SidebarProps) {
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
          <strong>{studioName ?? 'Студия'}</strong>
          <span>Кабинет студии</span>
        </div>
      </div>

      <div className="fs-nav-label">
        Управление
      </div>

      <nav
        className="fs-navigation"
        aria-label="Кабинет студии"
      >
        {navigation.map((item) => (
          <button
            key={item.id}
            type="button"
            className={`fs-nav-item ${
              page === item.id ? 'is-active' : ''
            }`}
            aria-current={
              page === item.id ? 'page' : undefined
            }
            title={item.label}
            onClick={() => onNavigate(item.id)}
          >
            <Icon name={item.icon} size={19} />
            <span>{item.label}</span>
          </button>
        ))}
      </nav>

      <div className="fs-sidebar-bottom">
        {guestChatAvailable ? <a
          href="/chat"
          className="fs-nav-item"
          title="Чат гостя"
        >
          <Icon name="chat" size={19} />
          <span>Чат гостя</span>
          <Icon name="external" size={14} />
        </a> : <button type="button" className="fs-nav-item" title="Пригласить гостя"
          onClick={() => onNavigate('onboarding')}>
          <Icon name="chat" size={19} />
          <span>Пригласить гостя</span>
        </button>}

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
