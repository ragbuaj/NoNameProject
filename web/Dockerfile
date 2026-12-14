# syntax=docker/dockerfile:1

FROM node:26-alpine AS builder
WORKDIR /src

COPY package.json package-lock.json ./
RUN npm ci

COPY . .
# Placeholder OIDC values satisfy the production build check; real values are
# injected at container startup into /env-config.js (ADR-0001).
ARG VITE_OIDC_AUTHORITY=https://runtime.invalid
ARG VITE_OIDC_CLIENT_ID=runtime
ENV VITE_OIDC_AUTHORITY=${VITE_OIDC_AUTHORITY}
ENV VITE_OIDC_CLIENT_ID=${VITE_OIDC_CLIENT_ID}
RUN npm run build

FROM nginx:1.28-alpine
ENV API_UPSTREAM=http://api:8080

COPY --from=builder /src/dist /usr/share/nginx/html
COPY nginx.conf.template /etc/nginx/templates/default.conf.template
COPY docker-entrypoint.sh /docker-entrypoint.d/40-env-config.sh
RUN sed -i 's/\r$//' /docker-entrypoint.d/40-env-config.sh \
 && chmod +x /docker-entrypoint.d/40-env-config.sh

EXPOSE 80

HEALTHCHECK --interval=15s --timeout=3s --start-period=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:80/nginx-health || exit 1
