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

FROM alpine:3.23
RUN apk add --no-cache ca-certificates && addgroup -S campus && adduser -S -G campus campus
ARG REVISION=local
LABEL org.opencontainers.image.revision=${REVISION}
WORKDIR /app
COPY --from=backend /campusclaw /usr/local/bin/campusclaw
COPY --from=frontend /project/dist ./static
RUN mkdir var && chown campus:campus var
ENV STATIC_DIR=/app/static
USER campus
ENTRYPOINT ["/usr/local/bin/campusclaw"]
CMD ["app"]
