# 本质评测环境说明

## 项目

- 项目编号：`hwj-gowork-0032`
- 项目名称：展柜微环境巡检服务
- 项目说明：管理展柜、藏品组、传感器、阈值方案、读数窗口、连续超限风险和处置记录的 Go 服务

## 固定环境

- Go toolchain：`go1.26.5`
- go.mod language version：`go 1.21`
- GOTOOLCHAIN：`local`
- 支持平台：`linux/amd64`、`linux/arm64`
- Docker 基础镜像：`golang:1.26.5-bookworm`
- Docker manifest：`golang@sha256:53eeac89074db483fdf0ab3be1df32bf6e47562263d2d0d6baa7f26acb4957dd`

## 构建

```bash
./build_benzhi_docker.sh hwj-gowork-0032:benzhi-amd64 linux/amd64
./build_benzhi_docker.sh hwj-gowork-0032:benzhi-arm64 linux/arm64
```

## 运行

```bash
docker run --rm -it --network none hwj-gowork-0032:benzhi-amd64 bash
```

## 容器内验证

```bash
go version
go env GOTOOLCHAIN GOPROXY GOMODCACHE GOCACHE
go test ./...
go vet ./...
go build ./...
```

---

# 项目 README 同步内容

# 展柜微环境巡检服务

这是一个使用 Go 标准库实现的展柜温湿度巡检服务。它管理藏品组、展柜、传感器、阈值方案、读数窗口和风险处置记录，并通过线程安全的内存存储提供 JSON HTTP API。

## 核心规则

- 阈值方案按发布顺序获得递增版本号；新窗口绑定创建时的最新已发布版本及阈值快照，既有窗口不受后续发布影响。
- 传感器必须启用且属于目标展柜。读数不能早于窗口开始时间、晚于服务当前时间，窗口内时间必须严格递增。
- 温度有效范围为 `-100` 至 `100` 摄氏度，湿度有效范围为 `0` 至 `100` `%RH`。
- 连续超限达到方案要求后，窗口会自动关闭并进入该展柜的活动处置；同一展柜后续触发的窗口会加入同一条 `pending` 或 `in_progress` 处置。
- 处置状态只能按 `pending -> in_progress -> closed` 推进。关闭后的处置保留历史，但不再出现在当前风险查询中。
- 当前风险结果按展柜 ID 稳定排序，每个结果中的窗口 ID 也稳定排序；没有风险时返回空数组 `[]`。

## 项目结构

```text
.
├── cmd/server/main.go
├── internal/clock/clock.go
├── internal/domain/entities.go
├── internal/httpapi/handler.go
├── internal/service/service.go
├── internal/store/memstore.go
├── docs/API.md
└── docs/examples.md
```

## 本地运行

项目保持 Go 1.21 语言兼容性：

```bash
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
go build ./...
go run ./cmd/server
```

服务默认监听 `:8080`，可通过 `PORT` 环境变量修改端口。

## 完整调用示例

下面的命令依赖 `jq` 保存接口返回的 ID。读数时间由服务启动后的当前 UTC 时间生成，格式为 RFC3339。

```bash
BASE_URL=http://127.0.0.1:8080

CG_ID=$(curl -fsS -X POST "$BASE_URL/api/collection-groups" \
  -H 'Content-Type: application/json' \
  -d '{"name":"书画藏品组","sensitivity_level":4}' | jq -r '.data.id')

SC_ID=$(curl -fsS -X POST "$BASE_URL/api/showcases" \
  -H 'Content-Type: application/json' \
  -d "{\"name\":\"一号展柜\",\"collection_group_id\":\"$CG_ID\"}" | jq -r '.data.id')

SENSOR_ID=$(curl -fsS -X POST "$BASE_URL/api/sensors" \
  -H 'Content-Type: application/json' \
  -d "{\"showcase_id\":\"$SC_ID\",\"type\":\"temp_humidity\"}" | jq -r '.data.id')

SCHEME_ID=$(curl -fsS -X POST "$BASE_URL/api/threshold-schemes" \
  -H 'Content-Type: application/json' \
  -d '{"name":"书画标准方案","temp_max":30,"temp_min":15,"humidity_max":70,"humidity_min":30,"consecutive_exceed_count":3}' | jq -r '.data.id')

curl -fsS -X POST "$BASE_URL/api/threshold-schemes/$SCHEME_ID/publish"

WINDOW_ID=$(curl -fsS -X POST "$BASE_URL/api/reading-windows" \
  -H 'Content-Type: application/json' \
  -d "{\"showcase_id\":\"$SC_ID\",\"sensor_id\":\"$SENSOR_ID\"}" | jq -r '.data.id')

for TEMPERATURE in 35 36 37; do
  READING_TIME=$(date -u '+%Y-%m-%dT%H:%M:%SZ')
  curl -fsS -X POST "$BASE_URL/api/reading-windows/$WINDOW_ID/readings" \
    -H 'Content-Type: application/json' \
    -d "{\"time\":\"$READING_TIME\",\"temperature\":$TEMPERATURE,\"humidity\":80}"
  sleep 1
done

curl -fsS "$BASE_URL/api/risk-showcases"
```

风险查询响应中的处置 ID 不公开返回。需要推进处置时，调用方应使用创建处置后在业务存储中获得的记录 ID：

```bash
curl -fsS -X POST "$BASE_URL/api/disposal-records/$DISPOSAL_ID/start"
curl -fsS -X POST "$BASE_URL/api/disposal-records/$DISPOSAL_ID/close"
```

接口字段和更多响应示例见 [docs/API.md](docs/API.md)，连续业务示例见 [docs/examples.md](docs/examples.md)。

## 错误响应

所有错误均返回 `{"error":"错误说明"}`：

- `400 Bad Request`：JSON、时间格式、数值范围或其他输入不合法。
- `404 Not Found`：父资源、目标记录或路径不存在。
- `409 Conflict`：资源归属、启用状态、方案发布状态、窗口状态或处置状态与操作冲突。
- `405 Method Not Allowed`：接口不支持当前 HTTP 方法，并返回 `Allow` 响应头。

## 容器构建

两个构建脚本都必须依次接收镜像名和目标平台，支持 `linux/amd64` 与 `linux/arm64`：

`benzhi.Dockerfile` 与项目 `Dockerfile` 保持逐字一致，评测入口使用 `build_benzhi_docker.sh` 构建。

```bash
./build_docker.sh hwj-gowork-0032:amd64 linux/amd64
./build_docker.sh hwj-gowork-0032:arm64 linux/arm64
./build_benzhi_docker.sh hwj-gowork-0032:benzhi-amd64 linux/amd64
./build_benzhi_docker.sh hwj-gowork-0032:benzhi-arm64 linux/arm64
```

可通过 `BUILDER` 环境变量指定 `docker buildx` builder。项目构建上下文不依赖第三方 Go 模块。
