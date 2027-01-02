import { useState } from 'react'
import { Link, useLocation } from 'react-router'

import { Button } from '../../shared/ui/Button'
import { Field } from '../../shared/ui/Field'
import { Notice } from '../../shared/ui/Notice'
import { useSubmit } from '../../shared/ui/useSubmit'
import { AuthCard } from './AuthCard'
import { useSession } from './session'
import { checkEmail } from './validate'

export function LoginPage() {
  const { login } = useSession()
  const notice = (useLocation().state as { notice?: string } | null)?.notice
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const { busy, error, tried, submit } = useSubmit(() => login(email.trim(), password), {
    valid: !checkEmail(email) && password !== '',
  })

  return (
    <AuthCard title="Вход" footer={<>Нет аккаунта? <Link to="/register">Создать</Link></>}>
      <form onSubmit={submit} noValidate>
        {notice && !error && <Notice kind="success">{notice}</Notice>}
        {error && <Notice kind="error">{error}</Notice>}
        <Field label="Почта" type="email" autoComplete="username" value={email} onChange={setEmail} error={tried ? checkEmail(email) : undefined} />
        <Field label="Пароль" type="password" autoComplete="current-password" value={password} onChange={setPassword} error={tried && !password ? 'Введите пароль' : undefined} />
        <Button type="submit" busy={busy}>Войти</Button>
      </form>
      <Link className="muted" to="/forgot-password">Забыли пароль?</Link>
    </AuthCard>
  )
}
