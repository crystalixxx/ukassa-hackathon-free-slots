import createClient from 'openapi-fetch'
import type { paths, components, operations } from './schema'

// A studio administrator and each guest receive separate invitation links.
// The fragment stays in the browser. Refreshes in this tab reuse its session.
function session(role: 'studio' | 'guest') {
  const key = 'freeslot.' + role
  const url = new URL(window.location.href)
  const fragment = new URLSearchParams(url.hash.slice(1))
  const invitation = fragment.get(role + '_token')
  if (invitation) {
    sessionStorage.setItem(key, invitation)
    fragment.delete(role + '_token')
    url.hash = fragment.toString()
    window.history.replaceState(window.history.state, '', url)
  }
  const token = sessionStorage.getItem(key) ?? 'local-' + role
  return createClient<paths>({ baseUrl: '/api', headers: { Authorization: 'Bearer ' + token } })
}
export const guest = session('guest')
export const studio = session('studio')
export type Message = components['schemas']['Msg']
export type Quote = components['schemas']['Quote']
export type Booking = components['schemas']['BookingStatus']
export type Schedule =
  operations['get_studio_schedule']['responses'][200]['content']['application/json']
export type Results =
  operations['get_studio_results']['responses'][200]['content']['application/json']

export function checked<T>(result: {
  data?: T
  error?: { message?: string }
  response: Response
}): T {
  if (result.data === undefined || !result.response.ok) {
    throw new Error(result.error?.message ?? `Ошибка HTTP ${result.response.status}`)
  }
  return result.data
}
export function problem(error: unknown) {
  return error instanceof Error ? error.message : 'Не удалось связаться с сервером.'
}
export function money(minor: number): string {
  return new Intl.NumberFormat('ru-RU', {
    style: 'currency',
    currency: 'RUB',
    minimumFractionDigits: minor % 100 === 0 ? 0 : 2,
    maximumFractionDigits: 2,
  }).format(minor / 100)
}
export const date = (value: string) =>
  new Intl.DateTimeFormat('ru-RU', {
    weekday: 'long',
    day: 'numeric',
    month: 'long',
    hour: '2-digit',
    minute: '2-digit',
    timeZone: 'Europe/Moscow',
  }).format(new Date(value))
