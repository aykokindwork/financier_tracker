import { useSubmit } from '../../shared/ui/useSubmit'
import { useSession } from './session'

export function LogoutButton() {
  const { logout } = useSession()
  const { busy, error, submit } = useSubmit(logout)
  return (
    <div className="logout">
      {error && <span className="error-text" role="alert">{error}</span>}
      <button type="button" className="link" disabled={busy} onClick={submit}>Выйти</button>
    </div>
  )
}
