import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'

import { setAccess } from '../shared/api/client'
import { Backend } from '../test/backend'
import { App } from './App'

let backend: Backend

beforeEach(() => {
  backend = new Backend()
  vi.stubGlobal('fetch', backend.fetch)
  setAccess(null)
})
afterEach(cleanup)

function open(path = '/') {
  render(<MemoryRouter initialEntries={[path]}><App /></MemoryRouter>)
}

const button = (name: string) => screen.findByRole('button', { name })

test('новый человек: регистрация, вход сразу, выход', async () => {
  open()
  await userEvent.click(await screen.findByRole('link', { name: 'Создать' }))
  await userEvent.type(screen.getByLabelText('Почта'), ' anya@test.io ')
  await userEvent.type(screen.getByLabelText('Пароль'), 'password123')
  await userEvent.click(await button('Создать аккаунт'))
  await screen.findByRole('heading', { name: 'Главная' })
  expect(backend.users.get('anya@test.io')).toBe('password123')

  await userEvent.click(await button('Выйти'))
  await screen.findByRole('heading', { name: 'Вход' })
  expect(backend.cookie).toBeNull()
})

test('страницу открыли заново: пароль не спрашивают', async () => {
  backend.signIn('anya@test.io')
  open('/login')
  await screen.findByRole('heading', { name: 'Главная' })
})

test('форма с ошибками не отправляется', async () => {
  open('/register')
  await userEvent.type(await screen.findByLabelText('Почта'), 'anya')
  await userEvent.type(screen.getByLabelText('Пароль'), '1234567')
  const before = backend.calls.length
  await userEvent.click(await button('Создать аккаунт'))
  screen.getByText('Введите почту, например name@mail.com')
  expect(screen.getByLabelText('Пароль').getAttribute('aria-invalid')).toBe('true')
  expect(backend.calls.length).toBe(before)
})

test('неверный пароль и слишком много попыток', async () => {
  backend.users.set('anya@test.io', 'password123')
  open('/login')
  await userEvent.type(await screen.findByLabelText('Почта'), 'anya@test.io')
  await userEvent.type(screen.getByLabelText('Пароль'), 'wrong')
  await userEvent.click(await button('Войти'))
  expect((await screen.findByRole('alert')).textContent).toBe('Неверная почта или пароль.')

  backend.fail = { path: '/auth/login', status: 429, code: 'too_many_attempts', retryAfter: 170 }
  await userEvent.click(await button('Войти'))
  await screen.findByText('Слишком много попыток. Повторите через 3 мин.')
})

test('нет связи при открытии: не выкидываем, а предлагаем повторить', async () => {
  backend.signIn('anya@test.io')
  backend.offline = true
  open()
  await screen.findByRole('heading', { name: 'Нет связи с сервером' })
  backend.offline = false
  await userEvent.click(await button('Повторить'))
  await screen.findByRole('heading', { name: 'Главная' })
})

test('выйти без связи нельзя: вход на сервере ещё открыт', async () => {
  backend.signIn('anya@test.io')
  open()
  await screen.findByRole('heading', { name: 'Главная' })
  backend.offline = true
  await userEvent.click(await button('Выйти'))
  expect((await screen.findByRole('alert')).textContent).toContain('Нет связи')
  screen.getByRole('heading', { name: 'Главная' })
})

test('аккаунт создан, а вход не удался: отправляем на страницу входа', async () => {
  open('/register')
  await userEvent.type(await screen.findByLabelText('Почта'), 'anya@test.io')
  await userEvent.type(screen.getByLabelText('Пароль'), 'password123')
  backend.fail = { path: '/auth/login', status: 500, code: 'internal' }
  await userEvent.click(await button('Создать аккаунт'))
  await screen.findByText('Аккаунт создан. Войдите.')
})

test('сброс пароля: ссылка из письма, потом вход', async () => {
  backend.signIn('anya@test.io')
  open('/reset-password#token=good')
  await userEvent.type(await screen.findByLabelText('Новый пароль'), 'new-password')
  await userEvent.click(await button('Сохранить'))
  await screen.findByText('Пароль изменён. Войдите с новым.')
})

test('ссылка из письма устарела или неполная', async () => {
  open('/reset-password#token=old')
  await userEvent.type(await screen.findByLabelText('Новый пароль'), 'new-password')
  await userEvent.click(await button('Сохранить'))
  await screen.findByText(/Ссылка устарела/)
  cleanup()
  open('/reset-password')
  await screen.findByText(/Ссылка неполная/)
})

test('письмо: не выдаём, есть ли такой аккаунт', async () => {
  open('/forgot-password')
  await userEvent.type(await screen.findByLabelText('Почта'), 'nobody@test.io')
  await userEvent.click(await button('Отправить ссылку'))
  await screen.findByText(/Если аккаунт с почтой nobody@test.io есть/)
})
