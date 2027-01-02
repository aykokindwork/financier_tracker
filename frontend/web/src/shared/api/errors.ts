import { ApiError } from './client'

const texts: Record<string, string> = {
  network: 'Нет связи с сервером. Проверьте интернет и попробуйте ещё раз.',
  unauthorized: 'Сессия закончилась. Войдите заново.',
  invalid_credentials: 'Неверная почта или пароль.',
  already_exists: 'Аккаунт с такой почтой уже есть.',
  invalid_request: 'Проверьте, правильно ли заполнены поля.',
  password_too_long: 'Пароль слишком длинный.',
  reset_link_invalid: 'Ссылка устарела или уже использована. Запросите новую.',
}

/** Понятный текст для любой ошибки. */
export function errorText(err: unknown): string {
  if (!(err instanceof ApiError)) return 'Что-то пошло не так. Обновите страницу.'
  if (err.code === 'too_many_attempts') return `Слишком много попыток. Повторите ${wait(err.retryAfter)}.`
  return texts[err.code] ?? 'Ошибка на сервере. Попробуйте позже.'
}

function wait(seconds: number): string {
  if (seconds <= 0) return 'позже'
  return seconds < 60 ? `через ${seconds} с` : `через ${Math.ceil(seconds / 60)} мин`
}
