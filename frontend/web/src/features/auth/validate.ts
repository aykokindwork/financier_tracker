// Быстрая проверка до отправки. Окончательно решает backend.

export function checkEmail(email: string): string | undefined {
  return /^\S+@\S+\.\S+$/.test(email.trim()) ? undefined : 'Введите почту, например name@mail.com'
}

export function checkNewPassword(password: string): string | undefined {
  if ([...password].length < 8) return 'Не меньше 8 символов'
  // Ограничение bcrypt считается в байтах: русская буква занимает два.
  if (new TextEncoder().encode(password).length > 72) return 'Слишком длинный пароль'
  return undefined
}
