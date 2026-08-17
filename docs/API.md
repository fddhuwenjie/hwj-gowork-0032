# API 说明

服务使用 JSON 请求和响应。成功响应结构为 `{"data": ...}`，错误响应结构为 `{"error":"错误说明"}`。请求 JSON 中的未知字段、尾随第二个 JSON 值和无效字段会被拒绝。

## 创建藏品组

`POST /api/collection-groups`

```json
{"name":"书画藏品组","sensitivity_level":4}
```

`sensitivity_level` 只能取 1 至 5。

## 创建展柜

`POST /api/showcases`

```json
{"name":"一号展柜","collection_group_id":"cg-1"}
```

`collection_group_id` 必须指向已有藏品组。

## 创建传感器

`POST /api/sensors`

```json
{"showcase_id":"sc-2","type":"temp_humidity"}
```

省略或留空 `type` 时使用 `temp_humidity`。

## 创建并发布阈值方案

`POST /api/threshold-schemes`

```json
{"name":"标准方案","temp_max":30,"temp_min":15,"humidity_max":70,"humidity_min":30,"consecutive_exceed_count":3}
```

最高阈值必须大于最低阈值，湿度范围必须落在 0 至 100，连续次数必须大于 0。新方案初始状态为 `draft`。

`POST /api/threshold-schemes/{id}/publish` 将草稿发布，并分配严格递增的 `version`。已经发布的方案不能再次发布。

## 创建读数窗口

`POST /api/reading-windows`

```json
{"showcase_id":"sc-2","sensor_id":"sen-3"}
```

窗口会保存最新已发布方案的 ID 和阈值快照。传感器必须启用且属于指定展柜；没有已发布方案时返回冲突。

## 追加读数

`POST /api/reading-windows/{id}/readings`

```json
{"time":"2025-03-01T10:00:00Z","temperature":35,"humidity":80}
```

`time` 必须为 RFC3339，不能早于窗口开始时间或晚于服务当前时间，并且必须比该窗口上一条读数晚。温度范围为 -100 至 100，湿度范围为 0 至 100。达到连续超限次数后，本次请求会原子完成读数保存、处置创建或关联以及窗口关闭。

## 推进处置

- `POST /api/disposal-records/{id}/start`：将 `pending` 变为 `in_progress`。
- `POST /api/disposal-records/{id}/close`：将 `in_progress` 变为 `closed`。

重复推进或跳过状态会返回 `409 Conflict`。

## 查询当前风险

`GET /api/risk-showcases`

```json
{
  "data": [
    {
      "showcase_id": "sc-2",
      "showcase_name": "一号展柜",
      "collection_group_id": "cg-1",
      "sensitivity_level": 4,
      "risk_level": "medium",
      "reason": "温度超限 7.00°C，湿度超限 10.00%RH，连续超限持续 2s",
      "window_ids": ["rw-5", "rw-7"]
    }
  ]
}
```

结果只包含尚未关闭的处置，按 `showcase_id` 排序，`window_ids` 按字典序排序。接口不接受查询参数，无结果时 `data` 为 `[]`。

## 状态码

| 状态码 | 含义 |
| --- | --- |
| 200 | 查询、发布、追加或状态推进成功 |
| 201 | 资源创建成功 |
| 400 | JSON、字段、数值、时间或查询参数无效 |
| 404 | 资源或接口路径不存在 |
| 409 | 归属、方案、窗口或处置状态冲突 |
| 405 | HTTP 方法不支持 |
| 500 | 存储一致性等内部错误 |
