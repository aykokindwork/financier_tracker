import { useState } from 'react'
import { Link } from 'react-router'

import { forgotPassword } from '../../shared/api/api.gen'
import { Button } from '../../shared/ui/Button'
import { Field } from '../../shared/ui/Field'
import { Notice } from '../../shared/ui/Notice'
import { useSubmit } from '../../shared/ui/useSubmit'
import { AuthCard } from './AuthCard'
import { checkEmail } from './validate'

export function ForgotPasswordPage() {
  const [email, setEmail] = useState('')
  const [sent, setSent] = useState(false)
  const { busy, error, tried, submit } = useSubmit(
    async () => {
      await forgotPassword({ email: email.trim() })
      setSent(true)
    },
    { valid: !checkEmail(email) },
  )
  const back = <Link to="/login">Вернуться ко входу</Link>

  if (sent) {
    // Есть ли такой аккаунт, не говорим: иначе так можно проверять чужие почты.
    return (
      <AuthCard title="Проверьте почту" footer={back}>
        <Notice kind="success">Если аккаунт с почтой {email.trim()} есть, мы отправили на неё ссылку. Она действует 30 минут.</Notice>
      </AuthCard>
    )
  }

  return (
    <AuthCard title="Сброс пароля" footer={back}>
      <p className="muted">Отправим ссылку, по которой можно задать новый пароль.</p>
      <form onSubmit={submit} noValidate>
        {error && <Notice kind="error">{error}</Notice>}
        <Field label="Почта" type="email" autoComplete="username" value={email} onChange={setEmail} error={tried ? checkEmail(email) : undefined} />
        <Button type="submit" busy={busy}>Отправить ссылку</Button>
      </form>
    </AuthCard>
  )
}
