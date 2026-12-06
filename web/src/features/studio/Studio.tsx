
import { useEffect, useRef, useState } from 'react'

import {
  studio, guest,
  checked,
  problem,
  type Results,
  type PaymentReview,
  type StudioProfile,
  type WaitlistRow,
  type Schedule as ScheduleData,
} from '../../api/client'

import { pendingQuota } from './components/SessionQuota'
import { Sidebar, type StudioPage } from './components/Sidebar'
import { Header } from './components/Header'
import { Overview } from './pages/Overview'
import { Schedule } from './pages/Schedule'
import { Waitlist } from './pages/Waitlist'
import { Onboarding } from './pages/Onboarding'

import './studio.css'

function pageFromUrl(): StudioPage | undefined {
  const page = new URLSearchParams(window.location.search).get('page')
  return page === 'overview' || page === 'schedule' || page === 'waitlist' || page === 'onboarding'
    ? page : undefined
}

export function Studio() {
  const [schedule, setSchedule] = useState<ScheduleData>()
  const [reviews, setReviews] = useState<PaymentReview[]>([])
  const [guestStudio, setGuestStudio] = useState<string>()
  const [results, setResults] = useState<Results>()
  const [profile, setProfile] = useState<StudioProfile>()
  const [requests, setRequests] = useState<WaitlistRow[]>()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [selectedPage, setPage] = useState<StudioPage | undefined>(pageFromUrl)
  const page = selectedPage ?? (profile?.has_upcoming_sessions === false ? 'onboarding' : 'overview')

  function navigate(next: StudioPage) {
    const url = new URL(window.location.href)
    if (url.searchParams.get('page') !== next) {
      url.searchParams.set('page', next)
      window.history.pushState(window.history.state, '', url)
    }
    setPage(next)
  }

  useEffect(() => {
    const restore = () => setPage(pageFromUrl())
    window.addEventListener('popstate', restore)
    return () => window.removeEventListener('popstate', restore)
  }, [])

  const commands = useRef(new Map<string, string>())
  const pendingRequest = useRef<Promise<void> | null>(null)
  const mutating = useRef(false)

  async function load() {
    const [sessions, sales, setup, list, invoices] = await Promise.all([
      studio.GET('/studio/schedule'),
      studio.GET('/studio/results'),
      studio.GET('/studio/onboarding'),
      studio.GET('/studio/waitlist'),
      studio.GET('/studio/payment-reviews'),
    ])

    const nextSchedule = checked(sessions)
    const nextResults = checked(sales)

    setSchedule(nextSchedule)
    if (nextSchedule.sessions.some(s => pendingQuota(s.session_id))) setPage(current => current ?? 'schedule')
    setResults(nextResults)
    setProfile(checked(setup))
    setRequests(checked(list).requests)
    setReviews(checked(invoices).reviews)
  }

  async function refresh(silent = false) {
    if (mutating.current || pendingRequest.current) {
      return
    }

    if (!silent) {
      setBusy(true)
      setError('')
    }

    const request = load()
    pendingRequest.current = request

    try {
      await request
    } catch (e) {
      if (!silent) {
        setError(problem(e))
      }
    } finally {
      pendingRequest.current = null

      if (!silent && !mutating.current) {
        setBusy(false)
      }
    }
  }

  useEffect(() => {
    const controller = new AbortController()
    void guest.GET('/guest/session', { signal: controller.signal }).then(({ data }) => {
      if (!controller.signal.aborted) setGuestStudio(data?.studio_id)
    }).catch(() => {})
    void refresh()

    const timer = window.setInterval(() => {
      if (document.visibilityState === 'visible') {
        void refresh(true)
      }
    }, 3000)

    return () => {
      controller.abort()
      window.clearInterval(timer)
    }
  }, [])

  async function mutate(run: () => Promise<unknown>) {
    if (mutating.current) throw new Error('Дождитесь завершения операции.')
    mutating.current = true
    setBusy(true)
    setError('')
    try {
      await pendingRequest.current?.catch(() => {})
      try {
        await run()
      } finally {
        await load().catch(() => setError('Не удалось обновить расписание. Нажмите «Обновить».'))
      }
    } finally {
      mutating.current = false
      setBusy(false)
    }
  }

  async function cancel(id: string): Promise<boolean> {
    const key = commands.current.get(id) ?? crypto.randomUUID()
    commands.current.set(id, key)
    try {
      await mutate(async () => checked(await studio.POST('/studio/bookings/{id}/cancel', {
        params: { path: { id } }, body: { command_id: key },
      })))
      commands.current.delete(id)
      return true
    } catch (e) {
      setError(problem(e))
      return false
    }
  }

  return (
    <div className="studio-app">
      <Sidebar
        page={page}
        studioName={profile?.name}
        guestChatAvailable={Boolean(profile && profile.studio_id === guestStudio)}
        onNavigate={navigate}
      />

      <div className="fs-main">
        <Header
          page={page}
          busy={busy}
          onRefresh={() => void refresh()}
        />

        <div className="fs-content">
          {error && (
            <div className="fs-error" role="alert">
              {error}
            </div>
          )}

          {profile?.accepts_deposits === false && (page === 'onboarding' || page === 'overview') && (
            <p className="fs-payment-notice">
              <strong>Предоплата пока не подключена.</strong>{' '}
              В чате можно бронировать занятия с нулевой предоплатой. Для остальных занятий агент сохранит заявку в очереди. Вы можете записать гостя вручную и принять оплату в студии.
              Для подключения магазина обратитесь к команде FreeSlot.
            </p>
          )}

          {page === 'overview' && (
            <Overview
              results={results}
              timezone={profile?.timezone}
              schedule={schedule}
              onOpenSchedule={() => navigate('schedule')}
            />
          )}

          {page === 'schedule' && (
            <Schedule
              reviews={reviews}
              acceptsDeposits={profile?.accepts_deposits}
              timezone={profile?.timezone}
              schedule={schedule}
              busy={busy}
              onCancel={cancel}
              mutate={mutate}
            />
          )}

          {page === 'waitlist' && <Waitlist requests={requests} />}
          {page === 'onboarding' && <Onboarding profile={profile} onImported={(next) => {
            navigate('onboarding')
            setProfile(next)
            void refresh()
          }} />}
        </div>
      </div>
    </div>
  )
}
