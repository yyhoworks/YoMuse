FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata && \
    mkdir -p /app/dist /app/web/dist /data

WORKDIR /app

COPY dist/yomovie-linux-amd64 /app/yomovie
COPY dist/mp_core_wasm.wasm /app/dist/mp_core_wasm.wasm
COPY web/dist /app/web/dist

RUN chmod +x /app/yomovie

ENV YOMOVIE_ADDR=":8798" \
    YOMOVIE_DATA_DIR="/data" \
    YOMOVIE_WASM_PATH="/app/dist/mp_core_wasm.wasm" \
    YOMOVIE_WEB_DIST="/app/web/dist" \
    TZ="Asia/Shanghai"

EXPOSE 8798

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8798/healthz || exit 1

ENTRYPOINT ["/app/yomovie"]
