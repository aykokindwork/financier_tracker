import { useState } from 'react'
import { Link, useNavigate } from 'react-router'

import { register } from '../../shared/api/api.gen'
import { Button } from '../../shared/ui/Button'
import { Field } from '../../shared/ui/Field'
import { Notice } from '../../shared/ui/Notice'
import { useSubmit } from '../../shared/ui/useSubmit'
import { AuthCard } from './AuthCard'
import { useSession } from './session'
import { checkEmail, checkNewPassword } from './validate'

export function RegisterPage() {
  const { login } = useSession()
  const navigate = useNavigate()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const { busy, error, tried, submit } = useSubmit(
    async () => {
      await register({ email: email.trim(), password })
      try {
        await login(email.trim(), password)
      } catch {
        // Аккаунт уже создан, повторная регистрация дала бы ошибку.
        await navigate('/login', { state: { notice: 'Аккаунт создан. Войдите.' } })
      }
    },
    { valid: !checkEmail(email) && !checkNewPassword(password) },
  )

  return (
    <AuthCard title="Регистрация" footer={<>Уже есть аккаунт? <Link to="/login">Войти</Link></>}>
      <form onSubmit={submit} noValidate>
        {error && <Notice kind="error">{error}</Notice>}
        <Field label="Почта" type="email" autoComplete="username" value={email} onChange={setEmail} error={tried ? checkEmail(email) : undefined} />
        <Field label="Пароль" type="password" autoComplete="new-password" hint="Не меньше 8 символов" value={password} onChange={setPassword} error={tried ? checkNewPassword(password) : undefined} />
        <Button type="submit" busy={busy}>Создать аккаунт</Button>
      </form>
    </AuthCard>
  )
}
