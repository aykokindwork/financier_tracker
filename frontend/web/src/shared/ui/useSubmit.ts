import { type SyntheticEvent, useRef, useState } from 'react'

import { errorText } from '../api/errors'

/** Отправка формы: защита от двойного нажатия, загрузка и текст ошибки. */
export function useSubmit(action: () => Promise<void>, { valid = true } = {}) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [tried, setTried] = useState(false) // ошибки полей показываем только после первой попытки
  const running = useRef(false)

  async function submit(e?: SyntheticEvent) {
    e?.preventDefault()
    setTried(true)
    if (!valid || running.current) return
    running.current = true
    setBusy(true)
    setError('')
    try {
      await action()
    } catch (err) {
      setError(errorText(err))
    } finally {
      running.current = false
      setBusy(false)
    }
  }

  return { busy, error, tried, submit }
}
