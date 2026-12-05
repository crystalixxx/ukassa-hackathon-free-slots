FROM node:22-bookworm-slim
WORKDIR /app/web
COPY web/package*.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
COPY api/openapi.json /app/api/openapi.json
CMD ["npm","run","dev","--","--host","0.0.0.0"]
