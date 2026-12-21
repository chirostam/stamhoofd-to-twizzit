FROM --platform=$BUILDPLATFORM golang:1-bookworm AS builder
ARG TARGETOS
ARG TARGETARCH
WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY src ./src

ENV CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH
RUN go build -trimpath -ldflags="-s -w" -o /out/stamhoofd-twizzit ./src \
  && go build -trimpath -ldflags="-s -w" -o /out/playwright github.com/mxschmitt/playwright-go/cmd/playwright

FROM debian:bookworm-slim AS runner

RUN apt-get update \
  && apt-get install -y --no-install-recommends ca-certificates \
  && rm -rf /var/lib/apt/lists/*

RUN groupadd --system --gid 1001 app \
  && useradd --system --uid 1001 --gid app --create-home --home-dir /home/app app

COPY --from=builder /out/stamhoofd-twizzit /usr/local/bin/stamhoofd-twizzit
COPY --from=builder /out/playwright /usr/local/bin/playwright

RUN HOME=/home/app playwright install --with-deps chromium \
  && chown -R app:app /home/app \
  && rm -rf /var/lib/apt/lists/*

RUN mkdir -p /data /data/session /data/screenshots \
  && chown -R app:app /data
WORKDIR /data
VOLUME ["/data", "/data/session", "/data/screenshots"]

USER app
ENV HOME=/home/app \
  HEADLESS=1 \
  TWIZZIT_SESSION_DIR=/data/session \
  PLAYWRIGHT_SCREENSHOTS_DIR=/data/screenshots

ENTRYPOINT ["stamhoofd-twizzit"]
CMD ["-out", "/data/contact_import.csv", "-upload"]
