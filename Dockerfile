# The Makefile uses the same Node and Go images; change them together.
FROM node:26.15.1-trixie-slim@sha256:a74d637856659a6f5bb7e8e815a0c9c0be1901711ae0d0279c1e8a53e8d0c27e AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY web .
RUN npm run build

FROM golang:1.27.4-trixie@sha256:0265811751813d84b20ece57dc7af6c2f9832595c5e8dc3d138f05aca9f9bf28 AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist web/dist
ARG VERSION=dev
# How many CPUs the compiler uses, all if it is not given.
ARG GOMAXPROCS
RUN --mount=type=cache,target=/root/.cache/go-build \
    go build -tags webassets -trimpath \
        -ldflags "-s -w -X mikao/internal/version.Version=${VERSION}" \
        -o /mikao ./cmd/mikao

FROM node:26.15.1-trixie-slim@sha256:a74d637856659a6f5bb7e8e815a0c9c0be1901711ae0d0279c1e8a53e8d0c27e AS renderer
COPY --from=web /src/web/dist-renderer/renderer.js /renderer.js
USER node
ENV RENDERER_HOST=0.0.0.0
CMD ["node", "/renderer.js"]

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /mikao /usr/local/bin/mikao
ENTRYPOINT ["mikao"]
