FROM node:22-bookworm-slim AS source
WORKDIR /app/web
COPY web/package*.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
COPY api/openapi.json /app/api/openapi.json

FROM source AS build
RUN npm run build

FROM nginx:stable-alpine AS public
COPY --from=build /app/web/dist /usr/share/nginx/html
COPY web/public.nginx.conf /etc/nginx/conf.d/default.conf

FROM source AS development
CMD ["npm","run","dev","--","--host","0.0.0.0"]
