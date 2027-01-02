import { defineConfig } from 'orval'

// Функции запросов и типы создаются из описания backend. Каждая функция вызывает request из client.ts.
export default defineConfig({
  api: {
    input: '../../api/openapi.json',
    output: {
      target: 'src/shared/api/api.gen.ts',
      client: 'fetch',
      mode: 'single',
      override: {
        mutator: { path: 'src/shared/api/client.ts', name: 'request' },
        fetch: { includeHttpResponseReturnType: false },
      },
    },
  },
})
