FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata && \
    mkdir -p /app/dist /app/web/dist /data

WORKDIR /app

ARG TARGETARCH=amd64
COPY dist/yomuse-linux-${TARGETARCH} /app/yomuse
COPY dist/mp_core_wasm.wasm /app/dist/mp_core_wasm.wasm
COPY web/dist /app/web/dist

RUN chmod +x /app/yomuse

ENV YOMUSE_ADDR=":8798" \
    YOMUSE_DATA_DIR="/data" \
    YOMUSE_WASM_PATH="/app/dist/mp_core_wasm.wasm" \
    YOMUSE_WEB_DIST="/app/web/dist" \
    TZ="Asia/Shanghai"

EXPOSE 8798

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8798/healthz || exit 1

ENTRYPOINT ["/app/yomuse"]
