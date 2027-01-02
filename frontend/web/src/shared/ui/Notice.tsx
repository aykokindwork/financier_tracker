import type { ReactNode } from 'react'

/** Сообщение над формой: зелёное об успехе, красное об ошибке. */
export function Notice({ kind, children }: { kind: 'success' | 'error'; children: ReactNode }) {
  return <div className={`notice ${kind}`} role={kind === 'error' ? 'alert' : 'status'}>{children}</div>
}
