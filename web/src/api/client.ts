import createClient from 'openapi-fetch'
import type { paths, components, operations } from './schema'

export function clientWithToken(token?: string) {
  return createClient<paths>({ baseUrl: '/api', headers: token ? { Authorization: 'Bearer ' + token } : undefined })
}
// Private administrator links and previously issued guest invitations use a fragment.
function session(role: 'studio' | 'guest') {
  const key = 'freeslot.' + role
  const url = new URL(window.location.href)
  if (/^\/s(?:\/|$)/.test(url.pathname)) return clientWithToken()
  const fragment = new URLSearchParams(url.hash.slice(1))
  const invitation = fragment.get(role + '_token')
  if (invitation) {
    sessionStorage.setItem(key, invitation)
    // Guest invitations issued before the chat moved to /chat used the root URL.
    if (role === 'guest' && url.pathname === '/') url.pathname = '/chat'
    fragment.delete(role + '_token')
    url.hash = fragment.toString()
    window.history.replaceState(window.history.state, '', url)
  }
  const token = sessionStorage.getItem(key) ?? (role === 'studio' ? 'local-studio' : undefined)
  return clientWithToken(token)
}
export const guest = session('guest')
export const studio = session('studio')
export type Message = components['schemas']['Msg']
export type Quote = components['schemas']['Quote']
export type Booking = components['schemas']['BookingStatus']
export type Schedule =
  operations['get_studio_schedule']['responses'][200]['content']['application/json']
export type PaymentReview = components['schemas']['StudioPaymentReview']
export type Results =
  operations['get_studio_results']['responses'][200]['content']['application/json']
export type WaitlistRow = components['schemas']['StudioWaitRequest']
export type StudioProfile = components['schemas']['StudioProfile']
export type Catalog = components['schemas']['OnboardingCatalog']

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
export function groupAmount(totalMinor: number, seats: number): string {
  const total = money(totalMinor)
  if (seats <= 1 || totalMinor === 0 || totalMinor % seats !== 0) return total
  return `${seats} × ${money(totalMinor / seats)} = ${total}`
}
export const date = (value: string, timeZone = 'Europe/Moscow') =>
  new Intl.DateTimeFormat('ru-RU', {
    weekday: 'long',
    day: 'numeric',
    month: 'long',
    hour: '2-digit',
    minute: '2-digit',
    timeZone,
  }).format(new Date(value))
