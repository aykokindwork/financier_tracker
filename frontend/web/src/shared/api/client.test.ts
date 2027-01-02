import { beforeEach, expect, test, vi } from 'vitest'

import { Backend } from '../../test/backend'
import { listAccounts, login } from './api.gen'
import { ApiError, refreshAccess, setAccess, setOnSessionEnd } from './client'

let backend: Backend
const ended = vi.fn()

beforeEach(async () => {
  backend = new Backend()
  vi.stubGlobal('fetch', backend.fetch)
  ended.mockClear()
  setOnSessionEnd(ended)
  setAccess(null)
  backend.signIn('anya@test.io')
  await refreshAccess()
  backend.calls = []
})

const count = (path: string) => backend.calls.filter((p) => p === path).length

test('access истёк, сразу пять запросов: одно обновление, все ответы получены', async () => {
  backend.access = -1
  await Promise.all([1, 2, 3, 4, 5].map(() => listAccounts()))
  expect(count('/auth/refresh')).toBe(1)
  expect(count('/accounts')).toBe(10)
  expect(ended).not.toHaveBeenCalled()
})

test('сессию закрыли на другом устройстве: один раз сообщаем, по кругу не ходим', async () => {
  backend.close()
  await expect(listAccounts()).rejects.toMatchObject({ status: 401 })
  expect(ended).toHaveBeenCalledOnce()
  expect(backend.calls).toEqual(['/accounts', '/auth/refresh'])
})

test('во время обновления пропала связь: сессия остаётся', async () => {
  backend.access = -1
  backend.fail = { path: '/auth/refresh', status: 502, code: 'bad_gateway' }
  await expect(listAccounts()).rejects.toMatchObject({ status: 502 })
  expect(ended).not.toHaveBeenCalled()
  backend.fail = null
  await expect(listAccounts()).resolves.toEqual([])
})

test('ответ не от backend: страница nginx вместо JSON', async () => {
  vi.stubGlobal('fetch', async () => new Response('<html>502</html>', { status: 502 }))
  await expect(listAccounts()).rejects.toEqual(new ApiError(502, 'internal'))
})

test('неверный пароль при входе не запускает обновление', async () => {
  setAccess(null)
  await expect(login({ email: 'anya@test.io', password: 'wrong' })).rejects.toMatchObject({ code: 'invalid_credentials' })
  expect(count('/auth/refresh')).toBe(0)
})
