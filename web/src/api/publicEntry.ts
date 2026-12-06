import createClient from 'openapi-fetch'
import type { paths } from './schema'
import { checked, clientWithToken } from './client'

// A read-write transaction serializes key creation across tabs of this browser.
// Reloading or copying the public URL never puts this key in the address bar.
function browserKey(studio: string): Promise<string> {
  return new Promise((resolve, reject) => {
    const open = indexedDB.open('freeslot-visitors', 1)
    open.onupgradeneeded = () => open.result.createObjectStore('studio-keys')
    open.onerror = () => reject(open.error)
    open.onsuccess = () => {
      const db = open.result
      const tx = db.transaction('studio-keys', 'readwrite')
      const store = tx.objectStore('studio-keys')
      const read = store.get(studio)
      let key: string
      read.onsuccess = () => {
        if (typeof read.result === 'string') {
          key = read.result
        } else {
          const bytes = crypto.getRandomValues(new Uint8Array(32))
          key = Array.from(bytes, b => b.toString(16).padStart(2, '0')).join('')
          store.add(key, studio)
        }
      }
      tx.oncomplete = () => { db.close(); resolve(key) }
      tx.onabort = () => { db.close(); reject(tx.error) }
    }
  })
}

const entry = createClient<paths>({ baseUrl: '/api' })

export async function enterStudio(id: string, signal: AbortSignal) {
  let key: string
  try {
    key = await browserKey(id)
  } catch {
    throw new Error('Для доступа к своим заявкам разрешите сохранение данных сайта в этом браузере.')
  }
  const session = checked(await entry.POST('/public/studios/{id}/session', {
    params: { path: { id } },
    body: { browser_key: key },
    signal,
  }))
  return { client: clientWithToken(session.guest_token), name: session.studio_name }
}
