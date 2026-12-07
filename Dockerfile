# Builds one image with the Go API and the React frontend.

FROM node:22-alpine AS web
WORKDIR /web
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

FROM golang:1.27-alpine AS api
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /chesser ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=api /chesser /chesser
COPY --from=web /web/dist /web
ENV STATIC_DIR=/web LISTEN_ADDR=:8080
EXPOSE 8080
USER nonroot
ENTRYPOINT ["/chesser"]
