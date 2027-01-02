import { useId } from 'react'

type Props = {
  label: string
  type: 'email' | 'password'
  autoComplete: string
  value: string
  onChange: (value: string) => void
  hint?: string
  error?: string
}

/** Поле с подписью. Ошибка заменяет подсказку. */
export function Field({ label, type, autoComplete, value, onChange, hint, error }: Props) {
  const id = useId()
  const note = error ?? hint
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      <input
        id={id}
        type={type}
        autoComplete={autoComplete}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        aria-invalid={!!error}
        aria-describedby={note ? `${id}-note` : undefined}
      />
      {note && <span id={`${id}-note`} className={error ? 'error-text' : 'muted small-text'}>{note}</span>}
    </div>
  )
}
