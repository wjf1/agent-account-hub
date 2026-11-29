# 多阶段构建：构建层用官方 golang（toolchain 由 go.mod 自动钉 1.27.4），运行层最小 alpine。
FROM golang:1.27-alpine AS build
WORKDIR /src
# 先拷依赖清单利用层缓存（本项目当前零第三方依赖，保留模式以备将来）。
COPY go.mod go.sum* ./
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/aah ./cmd/hub

FROM alpine:3.20
# 出站全是 HTTPS（qoder/doubao/workbuddy），需要 CA；tzdata 供东八区轮次计算。
RUN apk add --no-cache ca-certificates tzdata && \
    adduser -D -u 10001 -H app
COPY --from=build /out/aah /usr/local/bin/aah
USER app
WORKDIR /data
EXPOSE 7870
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s \
  CMD wget -qO- http://127.0.0.1:7870/healthz >/dev/null 2>&1 || exit 1
ENTRYPOINT ["/usr/local/bin/aah"]
CMD ["-config", "/data/config.json"]
