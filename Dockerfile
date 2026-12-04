FROM golang:1.27.1-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 GOWORK=off go build -trimpath -o /out/api ./cmd/api \
 && CGO_ENABLED=0 GOWORK=off go build -trimpath -o /out/migrate ./cmd/migrate \
 && CGO_ENABLED=0 GOWORK=off go build -trimpath -o /out/seed ./cmd/seed

FROM postgres:16-bookworm AS setup
WORKDIR /opt/neo-soft
COPY --from=build /out/migrate /out/seed ./
COPY migrations ./migrations
COPY scripts/db/bootstrap_roles.sql scripts/db/app_privileges.sql ./scripts/db/
COPY docker/setup.sh ./
ENTRYPOINT ["/bin/sh", "/opt/neo-soft/setup.sh"]

FROM swaggerapi/swagger-ui:v5.31.0 AS swagger

FROM debian:bookworm-slim AS api
WORKDIR /opt/neo-soft
COPY --from=build /out/api ./api
COPY --from=swagger /usr/share/nginx/html ./docs
COPY docker/swagger-initializer.js ./docs/swagger-initializer.js
COPY openapi.yaml ./docs/openapi.yaml
ENV API_ADDR=:8080 API_DOCS_DIR=/opt/neo-soft/docs
USER 10001:10001
EXPOSE 8080
ENTRYPOINT ["/opt/neo-soft/api"]
