FROM golang:1.25-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY docs ./docs
RUN go test ./... && go build -trimpath -o /out/api ./cmd/api

FROM golang:1.25-alpine AS tools
RUN CGO_ENABLED=0 go install -tags='no_clickhouse no_libsql no_mssql no_mysql no_sqlite3 no_vertica no_ydb no_duckdb' github.com/pressly/goose/v3/cmd/goose@v3.24.1

FROM alpine:3.22 AS migrate
COPY --from=tools /go/bin/goose /usr/local/bin/goose
COPY migrations /migrations
USER 10001:10001
ENTRYPOINT ["goose", "-dir", "/migrations"]
CMD ["up"]

FROM alpine:3.22 AS runtime
COPY --from=build /out/api /usr/local/bin/api
USER 10001:10001
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --retries=5 CMD wget -q -O /dev/null http://127.0.0.1:8080/health || exit 1
ENTRYPOINT ["/usr/local/bin/api"]
