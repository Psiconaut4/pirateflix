# Estágio 1: compila o frontend.
FROM node:22-alpine AS build
WORKDIR /app
COPY package.json package-lock.json* ./
# `npm ci` exige package-lock.json (gerado por `npm install` uma vez e versionado).
# Sem o lock, cai para `npm install` para não quebrar o build.
RUN if [ -f package-lock.json ]; then npm ci; else npm install; fi
COPY . .
RUN npm run build

# Estágio 2: nginx serve o `dist` e faz o proxy de /api, /stream e /subs.
FROM nginx:alpine
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/dist /usr/share/nginx/html
EXPOSE 80
HEALTHCHECK --interval=30s --timeout=3s --retries=3 CMD wget -qO- http://127.0.0.1/healthz || exit 1
