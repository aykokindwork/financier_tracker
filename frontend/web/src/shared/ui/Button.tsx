import type { ReactNode } from 'react'

type Props = { children: ReactNode; type?: 'button' | 'submit'; busy?: boolean; onClick?: () => void }

export function Button({ children, type = 'button', busy = false, onClick }: Props) {
  return (
    <button type={type} className="button" disabled={busy} aria-busy={busy} onClick={onClick}>
      {busy ? <span className="spinner small" /> : null}
      {children}
    </button>
  )
}
