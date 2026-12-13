// @vitest-environment jsdom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import App from './App'

let container: HTMLDivElement
let root: Root
const fetchMock = vi.fn<typeof fetch>()

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  fetchMock.mockReset()
  vi.stubGlobal('fetch', fetchMock)
  container = document.createElement('div')
  document.body.append(container)
  root = createRoot(container)
})

afterEach(() => {
  act(() => root.unmount())
  container.remove()
  vi.unstubAllGlobals()
})

it('shows loading and then the backend version from the same-origin request', async () => {
  let respond!: (response: Response) => void
  fetchMock.mockReturnValue(
    new Promise((resolve) => {
      respond = resolve
    }),
  )
  await act(async () => root.render(<App />))
  expect(container.querySelector('h1')?.textContent).toBe('Personal Finance Manager')
  expect(container.textContent).toContain('Версия интерфейса 1.0.0')
  expect(container.querySelector('[role="status"]')?.textContent).toContain(
    'Проверяем доступность сервера',
  )
  expect(fetchMock).toHaveBeenCalledExactlyOnceWith('/api/health', {
    signal: expect.any(AbortSignal),
  })

  await act(async () => respond(Response.json({ status: 'ready', version: 'v1-test' })))
  expect(container.querySelector('[role="status"]')?.textContent).toContain(
    'Сервер готов. Версия v1-test',
  )
})

it.each([
  ['HTTP 503', () => Promise.resolve(Response.json({ code: 'NOT_READY' }, { status: 503 }))],
  ['invalid response', () => Promise.resolve(Response.json({ status: 'ready', version: 1 }))],
  ['network error', () => Promise.reject(new Error('private network details'))],
])('shows a safe error for %s', async (_name, request) => {
  fetchMock.mockImplementation(request)
  await act(async () => root.render(<App />))
  expect(container.querySelector('[role="alert"]')?.textContent).toBe(
    'Сервер недоступен. Обновите страницу для повторной проверки.',
  )
})
