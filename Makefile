.PHONY: build run test test-unit test-e2e clean lint tidy docker-build docker-run help

# ---- 变量 ----
APP_NAME    := file-agent
BUILD_DIR   := ./bin
CMD_DIR     := ./cmd/server
CONFIG_PATH := ./configs/trpc_go.yaml
DOCKER_TAG  := file-agent:latest

# Go 编译参数
LDFLAGS := -s -w
GOFLAGS := -trimpath

# ---- 构建 ----

## build: 编译服务二进制
build:
	@echo "🔨 编译 $(APP_NAME)..."
	@mkdir -p $(BUILD_DIR)
	go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(BUILD_DIR)/$(APP_NAME) $(CMD_DIR)
	@echo "✅ 编译完成: $(BUILD_DIR)/$(APP_NAME)"

## run: 本地运行服务
run: build
	@echo "🚀 启动 $(APP_NAME)..."
	$(BUILD_DIR)/$(APP_NAME) -conf $(CONFIG_PATH)

## run-dev: 开发模式运行（使用 go run）
run-dev:
	@echo "🚀 开发模式启动..."
	go run $(CMD_DIR)/main.go -conf $(CONFIG_PATH)

# ---- 测试 ----

## test: 运行所有单元测试
test: test-unit

## test-unit: 运行单元测试（不含 E2E）
test-unit:
	@echo "🧪 运行单元测试..."
	go test -v -count=1 -race \
		./internal/config/... \
		./internal/extractor/... \
		./internal/tools/... \
		./internal/converter/... \
		./internal/agent/... \
		./internal/storage/... \
		./internal/prompt/...
	@echo "✅ 单元测试完成"

## test-e2e: 运行端到端测试（需要设置 LLM API Key 环境变量）
test-e2e:
	@echo "🧪 运行端到端测试..."
	go test -v -count=1 -timeout 300s ./tests/e2e/...
	@echo "✅ E2E 测试完成"

## test-all: 运行全部测试
test-all: test-unit test-e2e

## test-cover: 运行测试并生成覆盖率报告
test-cover:
	@echo "📊 生成测试覆盖率报告..."
	@mkdir -p $(BUILD_DIR)
	go test -coverprofile=$(BUILD_DIR)/coverage.out \
		./internal/config/... \
		./internal/extractor/... \
		./internal/tools/... \
		./internal/converter/... \
		./internal/agent/... \
		./internal/storage/... \
		./internal/prompt/...
	go tool cover -html=$(BUILD_DIR)/coverage.out -o $(BUILD_DIR)/coverage.html
	@echo "✅ 覆盖率报告: $(BUILD_DIR)/coverage.html"

# ---- 依赖管理 ----

## tidy: 整理 Go 依赖
tidy:
	@echo "📦 整理依赖..."
	go mod tidy
	@echo "✅ 依赖整理完成"

## vendor: 下载依赖到 vendor 目录
vendor:
	go mod vendor

# ---- 代码质量 ----

## lint: 代码检查（需要安装 golangci-lint）
lint:
	@echo "🔍 代码检查..."
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run ./...; \
	else \
		echo "⚠️  golangci-lint 未安装，跳过"; \
		go vet ./...; \
	fi

## fmt: 代码格式化
fmt:
	@echo "🎨 格式化代码..."
	gofmt -s -w .
	@echo "✅ 格式化完成"

# ---- Docker ----

## docker-build: 构建 Docker 镜像
docker-build:
	@echo "🐳 构建 Docker 镜像..."
	docker build -t $(DOCKER_TAG) .
	@echo "✅ 镜像构建完成: $(DOCKER_TAG)"

## docker-run: 运行 Docker 容器
docker-run:
	@echo "🐳 运行容器..."
	docker run -it --rm \
		-p 8080:8080 \
		-e OPENROUTER_API_KEY=$(OPENROUTER_API_KEY) \
		$(DOCKER_TAG)

# ---- 清理 ----

## clean: 清理编译产物
clean:
	@echo "🧹 清理..."
	rm -rf $(BUILD_DIR)
	@echo "✅ 清理完成"

# ---- 帮助 ----

## help: 显示帮助信息
help:
	@echo "文件处理 Agent (trpc-agent-go) - 可用命令："
	@echo ""
	@grep -E '^## ' $(MAKEFILE_LIST) | sed 's/## /  /'
	@echo ""
	@echo "示例："
	@echo "  make build        # 编译"
	@echo "  make run          # 编译并运行"
	@echo "  make test         # 运行单元测试"
	@echo "  make test-e2e     # 运行端到端测试"
	@echo "  make docker-build # 构建 Docker 镜像"
