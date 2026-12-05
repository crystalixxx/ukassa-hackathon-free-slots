import createClient from 'openapi-fetch'
import type { paths, components, operations } from './schema'

function session(token: string) {
  return createClient<paths>({ baseUrl: '/api', headers: { Authorization: 'Bearer ' + token } })
}
// Local development sessions. Real identity integration belongs at this boundary.
export const guest = session('local-guest')
export const studio = session('local-studio')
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
