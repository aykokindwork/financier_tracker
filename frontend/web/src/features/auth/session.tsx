import { createContext, type ReactNode, use, useCallback, useEffect, useMemo, useState } from 'react'

import * as api from '../../shared/api/api.gen'
import { refreshAccess, setAccess, setOnSessionEnd } from '../../shared/api/client'

/** loading: проверяем вход. offline: проверить не удалось, нет связи. */
type Status = 'loading' | 'offline' | 'guest' | 'user'

type Session = {
  status: Status
  login: (email: string, password: string) => Promise<void>
  logout: () => Promise<void>
  /** Забыть вход на этой странице: backend его уже закрыл. */
  forget: () => void
  retry: () => void
}

const Context = createContext<Session | null>(null)

// Cookie со входом одна на все вкладки. Вошли или вышли в одной: остальные перезагружаются,
// чтобы не показывать данные прежнего человека.
const tabs = new BroadcastChannel('session')

export function SessionProvider({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<Status>('loading')

  const check = useCallback(async () => {
    try {
      setStatus((await refreshAccess()) ? 'user' : 'guest')
    } catch {
      setStatus('offline')
    }
  }, [])

  const forget = useCallback(() => {
    setAccess(null)
    setStatus('guest')
  }, [])

  useEffect(() => {
    setOnSessionEnd(forget)
    tabs.onmessage = () => location.reload()
    void check()
  }, [check, forget])

  const session = useMemo<Session>(
    () => ({
      status,
      forget,
      login: async (email, password) => {
        setAccess(null)
        setAccess((await api.login({ email, password })).access_token)
        setStatus('user')
        tabs.postMessage('login')
      },
      logout: async () => {
        await api.logout()
        forget()
        tabs.postMessage('logout')
      },
      retry: () => {
        setStatus('loading')
        void check()
      },
    }),
    [status, forget, check],
  )

  return <Context value={session}>{children}</Context>
}

export function useSession(): Session {
  const session = use(Context)
  if (!session) throw new Error('useSession outside SessionProvider')
  return session
}
