import type { StudioProfile } from '../../../api/client'
import { StudioPublicLink } from '../components/StudioPublicLink'
import { ScheduleEditor } from '../components/ScheduleEditor'

interface Props {
  profile?: StudioProfile
  onSaved: (profile: StudioProfile) => void
  onOpenSchedule: () => void
  onOpenWaitlist: () => void
}

export function Onboarding({ profile, onSaved, onOpenSchedule, onOpenWaitlist }: Props) {
  if (!profile) return <p role="status">Загружаем профиль студии…</p>
  return <div className="fs-page">
    <div className="fs-page-heading">
      <h1>Подключение студии</h1>
      <p>{profile.name} · {profile.timezone}</p>
    </div>
    <StudioPublicLink path={profile.public_path} />
    {profile.has_upcoming_sessions ? <section className="fs-panel fs-onboarding">
      <h2>Расписание готово</h2>
      <p>Добавляйте даты и выставляйте свободные места в расписании. Клиентов можно пригласить в лист ожидания.</p>
      <div className="fs-form-row">
        <button className="fs-button" onClick={onOpenSchedule}>Открыть расписание</button>
        <button className="fs-text-button" onClick={onOpenWaitlist}>Перейти в лист ожидания</button>
      </div>
    </section> : <>
      {profile.configured && <p>Все занятия завершились. Добавьте предстоящие даты.</p>}
      <ScheduleEditor profile={profile} initial={!profile.configured} onSaved={onSaved} />
    </>}
  </div>
}
