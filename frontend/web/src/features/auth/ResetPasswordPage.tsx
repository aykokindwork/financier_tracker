import { useState } from 'react'
import { Link, useLocation, useNavigate } from 'react-router'

import { resetPassword } from '../../shared/api/api.gen'
import { Button } from '../../shared/ui/Button'
import { Field } from '../../shared/ui/Field'
import { Notice } from '../../shared/ui/Notice'
import { useSubmit } from '../../shared/ui/useSubmit'
import { AuthCard } from './AuthCard'
import { useSession } from './session'
import { checkNewPassword } from './validate'

/** Сюда ведёт ссылка из письма. Код стоит после #: эту часть адреса браузер на сервер не отправляет. */
export function ResetPasswordPage() {
  const { forget } = useSession()
  const navigate = useNavigate()
  const token = new URLSearchParams(useLocation().hash.slice(1)).get('token') ?? ''
  const [password, setPassword] = useState('')
  const { busy, error, tried, submit } = useSubmit(
    async () => {
      await resetPassword({ token, new_password: password })
      forget() // backend закрыл все входы
      await navigate('/login', { replace: true, state: { notice: 'Пароль изменён. Войдите с новым.' } })
    },
    { valid: !checkNewPassword(password) },
  )
  const again = <Link to="/forgot-password">Запросить новую ссылку</Link>

  if (!token) {
    return (
      <AuthCard title="Новый пароль" footer={again}>
        <Notice kind="error">Ссылка неполная. Откройте её из письма ещё раз.</Notice>
      </AuthCard>
    )
  }

  return (
    <AuthCard title="Новый пароль" footer={again}>
      <form onSubmit={submit} noValidate>
        {error && <Notice kind="error">{error}</Notice>}
        <Field label="Новый пароль" type="password" autoComplete="new-password" hint="Не меньше 8 символов" value={password} onChange={setPassword} error={tried ? checkNewPassword(password) : undefined} />
        <Button type="submit" busy={busy}>Сохранить</Button>
      </form>
    </AuthCard>
  )
}
