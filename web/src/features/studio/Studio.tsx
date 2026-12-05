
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

import './studio.css'

export function Studio() {
  const [schedule, setSchedule] = useState<ScheduleData>()
  const [results, setResults] = useState<Results>()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [page, setPage] = useState<StudioPage>('overview')

  const commands = useRef(new Map<string, string>())

  async function load() {
    const [sessions, sales] = await Promise.all([
      studio.GET('/studio/schedule'),
      studio.GET('/studio/results'),
    ])

    setSchedule(checked(sessions))
    setResults(checked(sales))
  }

  async function refresh() {
    setBusy(true)
    setError('')

    try {
      await load()
    } catch (e) {
      setError(problem(e))
    } finally {
      setBusy(false)
    }
  }

  useEffect(() => {
    void refresh()
  }, [])

  async function cancel(id: string) {
    setBusy(true)
    setError('')

    const key =
      commands.current.get(id) ?? crypto.randomUUID()

    commands.current.set(id, key)

    try {
      checked(
        await studio.POST('/studio/bookings/{id}/cancel', {
          params: { path: { id } },
          body: { command_id: key },
        }),
      )

      await load()
    } catch (e) {
      setError(problem(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="studio-app">
      <Sidebar page={page} onNavigate={setPage} />

      <div className="fs-main">
        <Header
          page={page}
          busy={busy}
          onRefresh={refresh}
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
        </div>
      </div>
    </div>
  )
}
