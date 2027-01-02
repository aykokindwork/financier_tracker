import { Outlet } from 'react-router'

import { LogoutButton } from '../features/auth/LogoutButton'

/** Общая рамка страниц после входа. */
export function Layout() {
  return (
    <>
      <header className="header">
        <span className="logo">Финансы</span>
        <LogoutButton />
      </header>
      <main className="page">
        <Outlet />
      </main>
    </>
  )
}
