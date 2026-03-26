FROM golang:1.21-alpine AS builder

WORKDIR /app

# 安装 git（内网依赖可能需要）
RUN apk add --no-cache git

COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /file-agent ./cmd/server

# ---- Runtime ----
FROM ubuntu:22.04

# 安装 LibreOffice + Pandoc + poppler-utils + ImageMagick + FFmpeg
RUN apt-get update && apt-get install -y --no-install-recommends \
    libreoffice-core \
    libreoffice-writer \
    libreoffice-calc \
    libreoffice-impress \
    pandoc \
    poppler-utils \
    imagemagick \
    ffmpeg \
    ca-certificates \
    fonts-noto-cjk \
    && rm -rf /var/lib/apt/lists/*

# 放宽 ImageMagick 安全策略（允许 SVG/HEIC 等格式转换）
RUN if [ -f /etc/ImageMagick-6/policy.xml ]; then \
        sed -i 's/<policy domain="coder" rights="none"/<policy domain="coder" rights="read|write"/g' /etc/ImageMagick-6/policy.xml; \
    fi

WORKDIR /app

# 拷贝二进制和配置文件
COPY --from=builder /file-agent /app/file-agent
COPY configs/config.yaml /app/configs/config.yaml
COPY configs/trpc_go.yaml /app/configs/trpc_go.yaml
COPY configs/prompts/ /app/configs/prompts/

# 创建临时目录
RUN mkdir -p /tmp/file-agent

EXPOSE 8080

# 通过 -conf 参数指定 tRPC 框架配置
ENTRYPOINT ["/app/file-agent", "-conf", "/app/configs/trpc_go.yaml"]
