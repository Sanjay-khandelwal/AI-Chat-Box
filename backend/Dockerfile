FROM golang:1.24-alpine AS builder

WORKDIR /src
COPY backend/go.mod backend/go.sum ./backend/
COPY code-execution-service/go.mod code-execution-service/go.sum ./code-execution-service/
WORKDIR /src/backend
RUN go mod download
COPY backend/ ./
COPY code-execution-service/ ../code-execution-service/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot

WORKDIR /app/backend
COPY --from=builder /out/server ./server
COPY --from=builder /src/code-execution-service/code-execution.yaml /app/code-execution-service/code-execution.yaml
ENV CODE_EXECUTION_CONFIG=/app/code-execution-service/code-execution.yaml
EXPOSE 8080
ENTRYPOINT ["/app/backend/server"]
