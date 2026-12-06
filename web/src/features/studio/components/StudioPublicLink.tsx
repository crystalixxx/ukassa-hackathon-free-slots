import { useState } from 'react'

export function StudioPublicLink({ path }: { path: string }) {
  const [copied, setCopied] = useState(false)
  const [error, setError] = useState('')
  const url = new URL(path, window.location.origin).href

  async function copy() {
    try {
      await navigator.clipboard.writeText(url)
      setCopied(true)
      setError('')
    } catch {
      setError('Выделите ссылку в поле и скопируйте вручную.')
    }
  }

  return <section className="fs-panel fs-onboarding">
    <h2>Ссылка для клиентов</h2>
    <p>Разместите её на сайте или отправьте клиентам. Каждый увидит только свои заявки и переписку со студией.</p>
    <label>Страница студии<input value={url} readOnly onFocus={e => e.currentTarget.select()} /></label>
    <div className="fs-form-row">
      <button type="button" className="fs-button" onClick={() => void copy()}>{copied ? 'Скопировано' : 'Скопировать ссылку'}</button>
      <a href={path} target="_blank" rel="noopener noreferrer">Открыть страницу</a>
    </div>
    {error && <p className="fs-error" role="status">{error}</p>}
  </section>
}
