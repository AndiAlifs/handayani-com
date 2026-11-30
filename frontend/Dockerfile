# Angular SPA: build with Node, serve the static bundle with unprivileged nginx
# (runs as uid 101 and listens on 8080, so the pod needs no root and no
# NET_BIND_SERVICE).
FROM node:20-alpine AS build

WORKDIR /app
COPY package*.json ./
RUN npm ci

COPY . .
# The production configuration swaps in environment.prod.ts (apiBaseUrl ''),
# so the bundle calls /api on whatever origin serves it.
RUN npm run build

FROM nginxinc/nginx-unprivileged:1.27-alpine
# Angular 18 application builder emits to dist/<name>/browser.
COPY --from=build /app/dist/handayani-com/browser /usr/share/nginx/html
COPY nginx/default.conf.template /etc/nginx/templates/default.conf.template
# Where /api is forwarded (see the template). compose and the cluster both
# name the gateway's service `core`.
ENV API_UPSTREAM=http://core:8080

EXPOSE 8080
