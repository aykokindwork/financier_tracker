# Этап 1: Node собирает сайт в обычные файлы. В готовый образ он не попадает.
FROM node:24-alpine AS build
WORKDIR /src
# Сначала только список библиотек: пока он не менялся, Docker берёт их из кэша.
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY . .
RUN npm run build

# Этап 2: nginx отдаёт файлы и передаёт /api в backend. Работает не от root.
FROM nginxinc/nginx-unprivileged:1.30-alpine
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /src/dist /usr/share/nginx/html
EXPOSE 8080
