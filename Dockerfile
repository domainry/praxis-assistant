FROM public.ecr.aws/docker/library/node:22-alpine@sha256:0a7108bf6c7bf5de370ffb1a3ed6be93d405b43ff159f681a8d18c0e2bc2e402 AS frontend
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend ./
RUN npm run build
COPY scripts/write-asset-manifest.mjs /src/write-asset-manifest.mjs
RUN mkdir -p /out/frontend && \
    node /src/write-asset-manifest.mjs /src/frontend/dist && \
    cd /src/frontend/dist && \
    find . -type f -print | sed 's#^\./##' | LC_ALL=C sort > /tmp/frontend-files.txt && \
    tar -cf /out/frontend/source-owned-app.tar -T /tmp/frontend-files.txt

FROM public.ecr.aws/docker/library/golang:1.26.0-alpine@sha256:d4c4845f5d60c6a974c6000ce58ae079328d03ab7f721a0734277e69905473e5 AS backend-dependencies
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN --mount=type=secret,id=go_module_proxy,env=GOPROXY \
    --mount=type=secret,id=go_module_netrc,target=/root/.netrc \
    GOWORK=off GOPROXY="${GOPROXY:-https://proxy.golang.org}" go mod download

FROM backend-dependencies AS backend
COPY backend ./
COPY frontend /src/frontend
COPY scripts/verify-architecture.sh /src/scripts/
COPY scripts/quality /src/scripts/quality
RUN apk add --no-cache bash && /src/scripts/verify-architecture.sh
ARG RUNTIME_VERSION=development
RUN GOWORK=off go build -mod=readonly -trimpath \
    -ldflags "-s -w -X main.runtimeVersion=$RUNTIME_VERSION" \
    -o /out/bin/product-runtime ./cmd/runtime && \
    GOWORK=off go build -mod=readonly -trimpath \
    -ldflags "-s -w" \
    -o /out/bin/product-gateway ./cmd/gateway

FROM public.ecr.aws/docker/library/alpine:3.22@sha256:5291449c3df73caf6ed85e649dec1b9e818b39a5d8c871e97afc13e9cd5e8fa8
RUN apk add --no-cache ca-certificates tzdata ffmpeg && addgroup -g 10001 -S app && adduser -u 10001 -S app -G app
WORKDIR /app
COPY --from=backend /out/bin/product-runtime /app/bin/product-runtime
COPY --from=backend /out/bin/product-gateway /app/bin/product-gateway
COPY --from=frontend /out/frontend /app/frontend
COPY backend/model.json /app/model.json
COPY deploy/production/runtime.env /app/runtime.env
COPY deploy/diagnostic-log-policy.json /app/diagnostic-log-policy.json
COPY scripts/cloud-entrypoint.sh /app/bin/cloud-entrypoint.sh
RUN mkdir -p /app/data /app/uploads /app/logs && chown app:app /app/data /app/uploads /app/logs
USER app
ENV APP_ENV=production DATABASE_MIGRATION_MODE=apply UPLOAD_DIR=/app/uploads RECORDER_AUDIO_DIR=/app/data/audio LOG_ENCODING=json LOG_CONSOLE=true LOG_DIRECTORY=/app/logs LOG_MAX_FILE_SIZE_MB=100 LOG_MAX_TOTAL_SIZE_MB=2048 LOG_RETENTION_DAYS=30 LOG_DIAGNOSTIC_ENABLED=true LOG_DIAGNOSTIC_FEATURES=http_server,http_client,sql,redis,object_store,smtp,mqtt,filesystem,process,scanner LOG_HTTP_CONTENT=false LOG_SQL_STATEMENT=false LOG_CONTENT_MAX_BYTES=16384 LOG_DIAGNOSTIC_POLICY_FILE=/app/diagnostic-log-policy.json
EXPOSE 8080 8083
ENTRYPOINT ["/app/bin/cloud-entrypoint.sh"]
