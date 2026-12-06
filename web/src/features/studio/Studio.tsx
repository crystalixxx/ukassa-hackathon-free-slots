
import { useEffect, useRef, useState } from 'react'

import {
  studio,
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

export function Studio() {
  const [schedule, setSchedule] = useState<ScheduleData>()
  const [reviews, setReviews] = useState<PaymentReview[]>([])
  const [results, setResults] = useState<Results>()
  const [profile, setProfile] = useState<StudioProfile>()
  const [requests, setRequests] = useState<WaitlistRow[]>()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [selectedPage, setPage] = useState<StudioPage>()
  const page = selectedPage ?? (profile?.has_upcoming_sessions === false ? 'onboarding' : 'overview')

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
    void refresh()

    const timer = window.setInterval(() => {
      if (document.visibilityState === 'visible') {
        void refresh(true)
      }
    }, 3000)

    return () => {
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

  function scheduleSaved(next: StudioProfile) {
    setProfile(next)
    setPage('schedule')
    void refresh()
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
        publicPath={profile?.public_path}
        onNavigate={setPage}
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

          {page === 'overview' && (
            <Overview
              results={results}
              timezone={profile?.timezone}
              schedule={schedule}
              onOpenSchedule={() => setPage('schedule')}
            />
          )}

          {page === 'schedule' && (
            <Schedule
              reviews={reviews}
              profile={profile}
              onSaved={scheduleSaved}
              timezone={profile?.timezone}
              schedule={schedule}
              busy={busy}
              onCancel={cancel}
              mutate={mutate}
            />
          )}

          {page === 'waitlist' && <Waitlist requests={requests} publicPath={profile?.public_path} />}
          {page === 'onboarding' && <Onboarding profile={profile} onSaved={scheduleSaved}
            onOpenSchedule={() => setPage('schedule')} onOpenWaitlist={() => setPage('waitlist')} />}
        </div>
      </div>
    </div>
  )
}
