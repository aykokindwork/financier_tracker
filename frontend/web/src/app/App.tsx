import { Navigate, Outlet, Route, Routes } from 'react-router'

import { ForgotPasswordPage } from '../features/auth/ForgotPasswordPage'
import { LoginPage } from '../features/auth/LoginPage'
import { RegisterPage } from '../features/auth/RegisterPage'
import { ResetPasswordPage } from '../features/auth/ResetPasswordPage'
import { SessionProvider, useSession } from '../features/auth/session'
import { HomePage } from '../features/home/HomePage'
import { Button } from '../shared/ui/Button'
import { Layout } from './Layout'

/** Все адреса сайта. */
export function App() {
  return (
    <SessionProvider>
      <Routes>
        <Route path="/reset-password" element={<ResetPasswordPage />} />
        <Route element={<GuestOnly />}>
          <Route path="/login" element={<LoginPage />} />
          <Route path="/register" element={<RegisterPage />} />
          <Route path="/forgot-password" element={<ForgotPasswordPage />} />
        </Route>
        <Route element={<UserOnly />}>
          <Route index element={<HomePage />} />
        </Route>
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </SessionProvider>
  )
}

function UserOnly() {
  const { status } = useSession()
  if (status === 'guest') return <Navigate to="/login" replace />
  return status === 'user' ? <Layout /> : <Starting />
}

function GuestOnly() {
  const { status } = useSession()
  if (status === 'user') return <Navigate to="/" replace />
  return status === 'guest' ? <Outlet /> : <Starting />
}

/** Пока неизвестно, есть ли вход: загрузка или нет связи. */
function Starting() {
  const { status, retry } = useSession()
  if (status === 'loading') return <div className="center" role="status" aria-label="Загрузка"><div className="spinner" /></div>
  return (
    <div className="center">
      <h1>Нет связи с сервером</h1>
      <p className="muted">Проверьте интернет и попробуйте ещё раз.</p>
      <Button onClick={retry}>Повторить</Button>
    </div>
  )
}
