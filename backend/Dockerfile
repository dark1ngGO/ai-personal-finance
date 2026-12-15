FROM golang:1.27.5-bookworm@sha256:d4287285014a0f2664e06158c254c19ac707abbdc2120e66cf6a5b6b6d29ed8f AS build
WORKDIR /src
ENV GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -o /out/server ./cmd/server

RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -o /out/db-init ./cmd/db-init

RUN mkdir -p /run/finance-proxy && chown 65532:65531 /run/finance-proxy && chmod 2750 /run/finance-proxy

FROM scratch AS db-init
COPY --from=build /out/db-init /app/db-init
USER 65532:65532
ENTRYPOINT ["/app/db-init"]

FROM scratch AS backend
COPY --from=build /run /run
COPY --from=build /out/server /app/server
USER 65532:65532
HEALTHCHECK --interval=5s --timeout=4s --retries=5 CMD ["/app/server", "healthcheck"]
ENTRYPOINT ["/app/server"]
