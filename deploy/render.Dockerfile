FROM node:24-alpine AS frontend
WORKDIR /project
COPY frontend/package*.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

FROM golang:1.26-alpine AS backend
WORKDIR /project
COPY go.mod go.sum ./
RUN go mod download
COPY backend/ ./backend/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /campusclaw ./backend

FROM qdrant/qdrant:v1.17.1
RUN groupadd -r campus && useradd -r -g campus campus && install -d -o campus -g campus /app/var
WORKDIR /app
COPY --from=backend /campusclaw /usr/local/bin/campusclaw
COPY --from=frontend /project/dist ./static
COPY deploy/render-start.sh /usr/local/bin/render-start
ENV STATIC_DIR=/app/static
USER campus
ENTRYPOINT ["/bin/sh", "/usr/local/bin/render-start"]
