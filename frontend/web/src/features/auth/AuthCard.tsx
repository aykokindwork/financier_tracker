import type { ReactNode } from 'react'

/** Рамка страниц входа: название, заголовок, форма и ссылки под ней. */
export function AuthCard({ title, children, footer }: { title: string; children: ReactNode; footer?: ReactNode }) {
  return (
    <main className="auth">
      <div className="logo">Финансы</div>
      <h1>{title}</h1>
      {children}
      {footer && <div className="auth-footer">{footer}</div>}
    </main>
  )
}
