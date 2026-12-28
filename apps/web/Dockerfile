# Build stage
FROM node:22-alpine AS builder

WORKDIR /app

COPY apps/web/package.json apps/web/package-lock.json ./
RUN npm ci

COPY apps/web/ ./
RUN npm run build

# Runtime stage: Caddy serves the static SPA and handles automatic Let's Encrypt HTTPS + reverse proxy
FROM caddy:2-alpine

COPY --from=builder /app/dist /srv/www
COPY infrastructure/reverse-proxy/Caddyfile /etc/caddy/Caddyfile

EXPOSE 80 443 443/udp
