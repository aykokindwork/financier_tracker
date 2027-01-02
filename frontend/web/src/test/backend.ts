/** Backend в памяти для тестов: повторяет правила входа настоящего. */
export class Backend {
  users = new Map<string, string>()
  calls: string[] = []
  cookie: number | null = null // refresh-токен в «браузере»
  access: number | null = null // единственный действующий access-токен
  offline = false
  fail: { path: string; status: number; code: string; retryAfter?: number } | null = null
  private last = 0

  signIn(email: string) {
    this.users.set(email, 'password123')
    this.cookie = ++this.last
  }

  fetch = async (url: string, init: RequestInit): Promise<Response> => {
    const path = url.replace(/^\/api/, '')
    this.calls.push(path)
    await new Promise((done) => setTimeout(done, 1))
    if (this.offline) throw new TypeError('Failed to fetch')
    if (this.fail?.path === path) return this.error(this.fail.status, this.fail.code, this.fail.retryAfter)
    const body = typeof init.body === 'string' ? JSON.parse(init.body) : {}
    switch (path) {
      case '/auth/register':
        if (this.users.has(body.email)) return this.error(409, 'already_exists')
        this.users.set(body.email, body.password)
        return json(201, { id: 1, email: body.email, created_at: '2027-01-02T00:00:00Z' })
      case '/auth/login':
        if (this.users.get(body.email) !== body.password) return this.error(401, 'invalid_credentials')
        return this.tokens()
      case '/auth/refresh':
        return this.cookie ? this.tokens() : this.error(401, 'unauthorized')
      case '/auth/forgot-password':
        return new Response(null, { status: 204 })
      case '/auth/reset-password':
        if (body.token !== 'good') return this.error(400, 'reset_link_invalid')
        this.close()
        return new Response(null, { status: 204 })
    }

    if (new Headers(init.headers).get('Authorization') !== `Bearer ${this.access}`) return this.error(401, 'unauthorized')
    if (path === '/auth/logout') {
      this.close()
      return new Response(null, { status: 204 })
    }
    return json(200, [])
  }

  close() {
    this.cookie = this.access = null
  }

  private tokens() {
    this.cookie = this.access = ++this.last
    return json(200, { access_token: String(this.access) })
  }

  private error(status: number, code: string, retryAfter?: number) {
    return json(status, { error: { code, message: code } }, retryAfter ? { 'Retry-After': String(retryAfter) } : {})
  }
}

function json(status: number, body: unknown, headers: Record<string, string> = {}) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json', ...headers } })
}
