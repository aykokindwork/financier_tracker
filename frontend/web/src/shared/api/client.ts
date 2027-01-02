import type { ErrorResponse } from './api.gen'

/** Ответ backend с ошибкой. Текст для человека по коду: errorText. */
export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    readonly retryAfter = 0, // через сколько секунд повторить
  ) {
    super(`${status} ${code}`)
  }
}

// access-токен живёт только в памяти: после закрытия вкладки его нет.
// Долгий refresh-токен хранит сам браузер в cookie, этому коду он недоступен.
let access: string | null = null
let refreshing: Promise<boolean> | null = null
let onSessionEnd = () => {}

export function setAccess(token: string | null) {
  access = token
}

/** Что сделать, когда backend закрыл сессию: вышли на другой вкладке, сменили пароль. */
export function setOnSessionEnd(fn: () => void) {
  onSessionEnd = fn
}

/**
 * Получает новый access-токен. false: нужно войти заново.
 * Нет связи или сбой backend это ошибка, а не false: из аккаунта при этом не выходим.
 * Несколько запросов сразу ждут одного обновления.
 */
export function refreshAccess(): Promise<boolean> {
  refreshing ??= doRefresh().finally(() => {
    refreshing = null
  })
  return refreshing
}

async function doRefresh(): Promise<boolean> {
  const res = await send('/auth/refresh', { method: 'POST' })
  if (res.status === 401) {
    access = null
    return false
  }

  const body = await read<{ access_token: string }>(res)
  access = body.access_token
  return true
}

/** Через неё идут все запросы. Истёк access-токен: обновляет его и повторяет запрос один раз. */
export async function request<T>(path: string, init: RequestInit): Promise<T> {
  const used = access
  let res = await send(path, init)
  if (res.status === 401 && used) {
    // Пока ждали ответ, токен мог обновить соседний запрос.
    if (access === used && !(await refreshAccess())) {
      onSessionEnd()
      throw new ApiError(401, 'unauthorized')
    }

    res = await send(path, init)
  }

  return read<T>(res)
}

async function send(path: string, init: RequestInit): Promise<Response> {
  const headers = new Headers(init.headers)
  if (access) headers.set('Authorization', `Bearer ${access}`)
  try {
    return await fetch('/api' + path, { ...init, headers })
  } catch {
    throw new ApiError(0, 'network')
  }
}

async function read<T>(res: Response): Promise<T> {
  if (res.status === 204) return undefined as T
  const body: unknown = await res.json().catch(() => null)
  if (res.ok && body !== null) return body as T
  // Ошибка не от backend (например, страница nginx): тела с кодом в ней нет.
  const code = (body as Partial<ErrorResponse> | null)?.error?.code ?? 'internal'
  throw new ApiError(res.status, code, Number(res.headers.get('Retry-After')) || 0)
}
