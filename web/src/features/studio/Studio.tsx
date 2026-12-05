
import { useEffect, useRef, useState } from 'react'

import {
  studio,
  checked,
  problem,
  type Results,
  type Schedule as ScheduleData,
} from '../../api/client'

import { Sidebar, type StudioPage } from './components/Sidebar'
import { Header } from './components/Header'
import { Overview } from './pages/Overview'
import { Schedule } from './pages/Schedule'
import { Waitlist } from './pages/Waitlist'

import './studio.css'

export function Studio() {
  const [schedule, setSchedule] = useState<ScheduleData>()
  const [results, setResults] = useState<Results>()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [page, setPage] = useState<StudioPage>('overview')

  const commands = useRef(new Map<string, string>())
  const pendingRequest = useRef<Promise<void> | null>(null)
  const cancelling = useRef(false)

  async function load() {
    const [sessions, sales] = await Promise.all([
      studio.GET('/studio/schedule'),
      studio.GET('/studio/results'),
    ])

    const nextSchedule = checked(sessions)
    const nextResults = checked(sales)

    setSchedule(nextSchedule)
    setResults(nextResults)
  }

  async function refresh(silent = false) {
    if (cancelling.current || pendingRequest.current) {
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

      if (!silent && !cancelling.current) {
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

  async function cancel(id: string): Promise<boolean> {
    if (cancelling.current) return false

    cancelling.current = true
    setBusy(true)
    setError('')

    try {
      if (pendingRequest.current) {
        await pendingRequest.current.catch(() => {})
      }

      const key =
        commands.current.get(id) ?? crypto.randomUUID()

      commands.current.set(id, key)

      const result = checked(
        await studio.POST('/studio/bookings/{id}/cancel', {
          params: {
            path: { id },
          },
          body: {
            command_id: key,
          },
        }),
      )

      if (!result.ok) {
        throw new Error('Не удалось отменить бронирование')
      }

      try {
        await load()
      } catch {
        setError(
          'Запись отменена, но не удалось обновить расписание',
        )
      }

      return true
    } catch (e) {
      setError(problem(e))
      return false
    } finally {
      cancelling.current = false
      setBusy(false)
    }
  }

  return (
    <div className="studio-app">
      <Sidebar
        page={page}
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
              schedule={schedule}
              onOpenSchedule={() => setPage('schedule')}
            />
          )}

          {page === 'schedule' && (
            <Schedule
              schedule={schedule}
              busy={busy}
              onCancel={cancel}
            />
          )}

          {page === 'waitlist' && <Waitlist />}
        </div>
      </div>
    </div>
  )
}
