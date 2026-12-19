# go-tdx-mcp

提供 [TDX 運輸資料流通服務](https://tdx.transportdata.tw/)臺灣大眾運輸資料的 Model Context Protocol（MCP）伺服器，以 Go、[
`github.com/minchao/go-tdx`](https://github.com/minchao/go-tdx) 與 [
`github.com/modelcontextprotocol/go-sdk`](https://github.com/modelcontextprotocol/go-sdk) 實作。

## 功能

- 21 個工具（預設啟用 9 個），預設涵蓋公車、鐵路、公共自行車與通阻公告：
    - 市區公車與公路客運：查路線、即時到站、班表。
    - 臺鐵、高鐵、捷運：查車站、時刻表、即時到離站、票價。
    - YouBike 等公共自行車：可借車輛與空位。
    - 公車、臺鐵、高鐵、捷運、航運的通阻公告與最新消息。
    - 選用：行事曆、附近站點、觀光景點、航班、船班、台灣好行、剩餘座位與列車位置，以及查任意 TDX 端點的 `tdx_query_raw`
      （見[工具](#工具)）。
- 直接輸入中文名稱：`台北`、`北市`、`Taipei` 都會解析成 `Taipei`，台與臺視為同一個字。`新竹` 這類有歧義的名稱會回傳錯誤並列出候選。
- 配合 TDX 的頻率限制：
    - 用戶端以 sliding window 限流（go-tdx 的 `WithRateLimit`）。
    - 每次工具呼叫有 API 請求數上限，在送出任何請求前就先檢查。
    - 參考資料快取 24 小時，同時查同一筆資料只對 TDX 送一次請求。
    - 額度用完時立刻回覆「約 N 秒後再試」，不會一直等待。
- 精簡的輸出：先排序再截斷，輸出上限 32 KiB，時間一律以 RFC 3339 的臺北時間表示。
- 傳輸方式：`stdio`，以及給遠端部署用的無狀態 Streamable HTTP（`/mcp`、`/healthz`、`/readyz`、Bearer 驗證、優雅關閉）。

## 事前準備

到 [TDX](https://tdx.transportdata.tw/) 註冊會員並建立 API 金鑰（Client Id 與 Client Secret）。免費的基礎會員每分鐘可呼叫 5
次，付費方案見[訂閱方案頁面](https://tdx.transportdata.tw/pricing)。

## 安裝

```bash
go install github.com/minchao/go-tdx-mcp/cmd/tdx-mcp@latest
```

也可以從原始碼以 `make build` 編譯，執行檔會產生在 `bin/tdx-mcp`。

### Docker

發布版本時會把多架構映像（`linux/amd64`、`linux/arm64`）推到 GHCR（`ghcr.io/minchao/go-tdx-mcp:<版本>`），附 SBOM 與
provenance。映像以 `distroless/static-debian13:nonroot` 為基底（沒有 shell），以 UID/GID `65532` 執行。

```bash
# stdio 模式（映像預設；stdin 關閉時程序就結束）
docker run --rm -i -e TDX_CLIENT_ID=... -e TDX_CLIENT_SECRET=... ghcr.io/minchao/go-tdx-mcp:0.1.0
# Streamable HTTP 模式（映像內的 TDX_MCP_ADDR 預設為 0.0.0.0:8080，因此必須設定 Bearer token）
docker run --rm -p 8080:8080 \
  -e TDX_CLIENT_ID=... -e TDX_CLIENT_SECRET=... \
  -e TDX_MCP_TRANSPORT=http \
  -e TDX_MCP_AUTH_TOKEN="your-bearer-token" \
  ghcr.io/minchao/go-tdx-mcp:0.1.0
```

### Kubernetes

映像預設是 stdio，Deployment 必須加上 `--transport=http`，否則容器會立刻結束並進入 `CrashLoopBackOff`。HTTP 模式提供 `/mcp`
（無狀態 Streamable HTTP，不需要 session affinity）、`/healthz`（liveness，程序在服務 HTTP 時一律 `200`）與 `/readyz`
（readiness，開始關閉後回 `503`）。

部署前先確認 TDX 方案：所有使用者共用同一把金鑰與額度。免費的基礎會員每分鐘只有 5 次，只適合單人以 stdio 使用；給多人共用至少需要銅級（每秒
5 次）。每個 replica 的限流器各自計算，`TDX_MCP_RATE_LIMIT` 要設成方案上限除以 replica 數，快取也是每個 replica 各一份，所以額度不多時用
1 個 replica 最划算。

以下設定符合 [`restricted` Pod Security Standard](https://kubernetes.io/docs/concepts/security/pod-security-standards/)：

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: go-tdx-mcp
spec:
  # 每個 replica 各自限流與快取；增加 replica 時要同步調低 TDX_MCP_RATE_LIMIT。
  replicas: 1
  selector:
    matchLabels:
      app: go-tdx-mcp
  template:
    metadata:
      labels:
        app: go-tdx-mcp
    spec:
      automountServiceAccountToken: false  # 伺服器不會呼叫 Kubernetes API
      # 必須大於 TDX_MCP_SHUTDOWN_DELAY + TDX_MCP_SHUTDOWN_TIMEOUT（5s + 10s）。
      terminationGracePeriodSeconds: 30
      securityContext:
        runAsNonRoot: true
        runAsUser: 65532
        runAsGroup: 65532
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: tdx-mcp
          # 固定版本（或 digest），不要用 :latest。
          image: ghcr.io/minchao/go-tdx-mcp:0.1.0
          args:
            - "--transport=http"
            - "--strict-auth"
          ports:
            - name: http
              containerPort: 8080
          env:
            - name: TDX_CLIENT_ID
              valueFrom:
                secretKeyRef:
                  name: go-tdx-mcp-secrets
                  key: tdx-client-id
            - name: TDX_CLIENT_SECRET
              valueFrom:
                secretKeyRef:
                  name: go-tdx-mcp-secrets
                  key: tdx-client-secret
            - name: TDX_MCP_AUTH_TOKEN
              valueFrom:
                secretKeyRef:
                  name: go-tdx-mcp-secrets
                  key: mcp-auth-token
            # 依方案設定（此例為銅級、1 個 replica），見「設定」的建議表。
            - name: TDX_MCP_RATE_LIMIT
              value: 5/s
            - name: TDX_MCP_CALL_BUDGET
              value: "5"
            - name: TDX_MCP_LOG_FORMAT
              value: json
            # 收到 SIGTERM 後先讓 /readyz 失敗並繼續服務，等 Pod 從 Service 移除再關閉
            # （distroless 沒有 sleep 可用於 preStop）。
            - name: TDX_MCP_SHUTDOWN_DELAY
              value: 5s
            - name: TDX_MCP_CACHE_MAX_BYTES
              value: 64MiB
            # 讓 Go GC 參考容器的記憶體上限。
            - name: GOMEMLIMIT
              valueFrom:
                resourceFieldRef:
                  resource: limits.memory
          readinessProbe:
            httpGet:
              path: /readyz
              port: http
            periodSeconds: 5
            failureThreshold: 1
          livenessProbe:
            httpGet:
              path: /healthz
              port: http
            initialDelaySeconds: 5
            periodSeconds: 20
          resources:
            requests:
              cpu: 50m
              memory: 128Mi
            limits:
              cpu: 500m
              memory: 256Mi
          securityContext:
            readOnlyRootFilesystem: true
            allowPrivilegeEscalation: false
            capabilities:
              drop: [ "ALL" ]
```

建立 Secret：

```bash
kubectl create secret generic go-tdx-mcp-secrets \
  --from-literal=tdx-client-id=... \
  --from-literal=tdx-client-secret=... \
  --from-literal=mcp-auth-token="$(openssl rand -hex 32)"
```

注意事項：

- 同 Pod 的 sidecar：SDK 的 DNS rebinding 防護會拒絕從 `127.0.0.1` 進來、但 `Host` 不是 localhost 的請求（`403`）。若驗證代理或
  service mesh 的 sidecar 轉送到 `127.0.0.1`，請設 `TDX_MCP_DISABLE_LOCALHOST_PROTECTION=true`（Istio 1.10 以後轉送到 Pod
  IP，不需要），並保留 Bearer 驗證。
- 記憶體：快取預設上限 64 MiB，`requests.memory` 約為快取上限的兩倍；記憶體較小時調低 `TDX_MCP_CACHE_MAX_BYTES`。
- 關閉流程：收到 `SIGTERM` 後 `/readyz` 開始回 `503`，繼續服務 `TDX_MCP_SHUTDOWN_DELAY`，再最多等`TDX_MCP_SHUTDOWN_TIMEOUT`
  讓進行中的請求完成。
- token 端點：TDX 的 token 端點每個 Client Id 每分鐘限 20 次；每個 replica 在第一次呼叫 API 時取得 token，之後快取 1
  天，正常情況不會碰到。

## 用戶端設定（stdio）

```json
{
  "mcpServers": {
    "tdx": {
      "command": "tdx-mcp",
      "env": {
        "TDX_CLIENT_ID": "your-client-id",
        "TDX_CLIENT_SECRET": "your-client-secret"
      }
    }
  }
}
```

Claude Code：

```bash
claude mcp add tdx --env TDX_CLIENT_ID=... --env TDX_CLIENT_SECRET=... -- tdx-mcp
```

沒有設定金鑰時伺服器仍可啟動並列出工具，但每次呼叫工具都會回傳申請金鑰的說明。

## 用戶端設定（HTTP）

連到以 HTTP 模式部署的伺服器（網址改成自己的位址；`/mcp` 是 MCP 端點）：

Claude Code：

```bash
claude mcp add --transport http tdx https://tdx-mcp.example.com/mcp --header "Authorization: Bearer your-bearer-token"
```

Cursor（`~/.cursor/mcp.json`）：

```json
{
  "mcpServers": {
    "tdx": {
      "url": "https://tdx-mcp.example.com/mcp",
      "headers": {
        "Authorization": "Bearer your-bearer-token"
      }
    }
  }
}
```

Claude Desktop 的設定檔只能啟動本機程序，可用 [`mcp-remote`](https://www.npmjs.com/package/mcp-remote) 轉接並帶上 Bearer
token（token 放在環境變數，避免參數中的空白在 Windows 上被拆開）：

```json
{
  "mcpServers": {
    "tdx": {
      "command": "npx",
      "args": [
        "mcp-remote",
        "https://tdx-mcp.example.com/mcp",
        "--header",
        "Authorization:${AUTH_HEADER}"
      ],
      "env": {
        "AUTH_HEADER": "Bearer your-bearer-token"
      }
    }
  }
}
```

## 設定

CLI flag 優先於環境變數。金鑰只能用環境變數設定，避免出現在 `ps` 的輸出中。

| 環境變數                               | CLI Flag                         | 預設值           | 說明                                                                                                                                                                                          |
|----------------------------------------|----------------------------------|------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `TDX_CLIENT_ID`                        |                                  |                  | TDX 金鑰的 Client Id                                                                                                                                                                          |
| `TDX_CLIENT_SECRET`                    |                                  |                  | TDX 金鑰的 Client Secret                                                                                                                                                                      |
| `TDX_MCP_STRICT_AUTH`                  | `--strict-auth`                  | `false`          | 缺少任一金鑰時，啟動即結束                                                                                                                                                                    |
| `TDX_MCP_TRANSPORT`                    | `--transport`                    | `stdio`          | `stdio` 或 `http`                                                                                                                                                                             |
| `TDX_MCP_ADDR`                         | `--addr`                         | `127.0.0.1:8080` | HTTP 模式的監聽位址（Docker 映像內預設 `0.0.0.0:8080`）                                                                                                                                       |
| `TDX_MCP_AUTH_TOKEN`                   |                                  |                  | HTTP 模式的 Bearer token；只能用環境變數設定。監聽非 loopback 位址時必須設定                                                                                                                  |
| `TDX_MCP_ALLOW_UNAUTHENTICATED`        | `--allow-unauthenticated`        | `false`          | 允許在非 loopback 位址不設 Bearer token（例如前面已有驗證代理）                                                                                                                               |
| `TDX_MCP_DISABLE_LOCALHOST_PROTECTION` | `--disable-localhost-protection` | `false`          | 關閉 loopback 請求的 DNS rebinding 防護（只給同 Pod 的 sidecar 使用）                                                                                                                         |
| `TDX_MCP_SHUTDOWN_DELAY`               | `--shutdown-delay`               | `0`              | HTTP 模式收到 SIGTERM 後，`/readyz` 回 `503` 並繼續服務的時間                                                                                                                                 |
| `TDX_MCP_SHUTDOWN_TIMEOUT`             | `--shutdown-timeout`             | `10s`            | HTTP 模式關閉時等待進行中請求的上限                                                                                                                                                           |
| `TDX_MCP_TOOLSETS`                     | `--toolsets`                     | `default`        | `default`（`bus,rail,bike,alert`）、`all`，或以逗號分隔：`bus`、`rail`、`bike`、`alert`、`common`、`nearby`、`tourism`、`tourism_ext`、`air`、`air_ext`、`ship`、`bus_ext`、`raw`、`rail_ext` |
| `TDX_MCP_RATE_LIMIT`                   | `--rate-limit`                   | `5/m`            | 每個時間窗口的 API 請求上限（`N/s` 或 `N/m`），設為 `0` 停用；請設成自己方案的上限                                                                                                            |
| `TDX_MCP_CALL_BUDGET`                  | `--call-budget`                  | `2`              | 每次工具呼叫最多送出的 TDX 請求數（不含快取命中與 token 請求）                                                                                                                                |
| `TDX_MCP_TIMEOUT`                      | `--timeout`                      | `30s`            | 單次上游請求的逾時，包含等待限流額度與 429 重試。整次工具呼叫的上限是它的 1.5 倍；Claude Desktop 等用戶端約 60 秒就會放棄，所以不要超過 `40s` |
| `TDX_MCP_MAX_CONCURRENCY`              | `--max-concurrency`              | `4`              | 同時對 TDX 發出的最大請求數                                                                                                                                                                   |
| `TDX_MCP_CACHE`                        | `--cache`                        | `true`           | 是否啟用記憶體 TTL 快取                                                                                                                                                                       |
| `TDX_MCP_CACHE_MAX_BYTES`              | `--cache-max-bytes`              | `64MiB`          | 快取的記憶體上限                                                                                                                                                                              |
| `TDX_MCP_LOG_LEVEL`                    | `--log-level`                    | `info`           | `debug`、`info`、`warn`、`error`（日誌一律寫到 stderr）                                                                                                                                       |
| `TDX_MCP_LOG_FORMAT`                   | `--log-format`                   | `text`           | `text` 或 `json`                                                                                                                                                                              |

各方案的建議設定：

| 方案             | `TDX_MCP_RATE_LIMIT` | `TDX_MCP_CALL_BUDGET` | `TDX_MCP_MAX_CONCURRENCY` |
|------------------|----------------------|-----------------------|---------------------------|
| 基礎會員（免費） | `5/m`                | `2`                   | `4`                       |
| 銅級             | `5/s`                | `5`                   | `4`                       |
| 銀級             | `10/s`               | `8`                   | `8`                       |
| 金級以上         | `30/s` 或 `50/s`     | `10`                  | `16`                      |

不同程序的限流器互相不知道對方用了多少額度，建議每把金鑰只跑一個程序。若 HTTP 模式必須跑多個 replica，`TDX_MCP_RATE_LIMIT`
要設成方案上限除以 replica 數（例如銀級 `10/s`、2 個 replica，各設 `5/s`）。

## 工具

| Toolset               | 工具                                                                                     | 說明                                                                                                                                                                                          |
|-----------------------|------------------------------------------------------------------------------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `bus`                 | `tdx_search_bus_routes`                                                                  | 依路線名稱查路線，或依起訖站牌找經過的路線                                                                                                                                                    |
| `bus`                 | `tdx_get_bus_arrivals`                                                                   | 路線上每一站的即時預估到站時間                                                                                                                                                                |
| `bus`                 | `tdx_get_bus_schedule`                                                                   | 指定日期的班表，可查起點或指定站牌的時刻                                                                                                                                                      |
| `rail`                | `tdx_search_rail_stations`                                                               | 查詢臺鐵、高鐵、捷運車站                                                                                                                                                                      |
| `rail`                | `tdx_get_rail_timetable`                                                                 | 兩站之間的臺鐵、高鐵班次                                                                                                                                                                      |
| `rail`                | `tdx_get_rail_live_board`                                                                | 臺鐵即時到離站與誤點、捷運下一班車                                                                                                                                                            |
| `rail`                | `tdx_get_rail_fare`                                                                      | 兩站之間的票價                                                                                                                                                                                |
| `bike`                | `tdx_get_bike_availability`                                                              | 依站名或位置查可借車輛與可還空位                                                                                                                                                              |
| `alert`               | `tdx_get_service_alerts`                                                                 | 公車、臺鐵、高鐵、捷運、航運的通阻公告，可加查最新消息                                                                                                                                        |
| `common`（選用）      | `tdx_get_calendar`                                                                       | 國定假日、補班日與連假                                                                                                                                                                        |
| `nearby`（選用）      | `tdx_find_nearby`                                                                        | 依座標查附近的公車站牌、捷運、臺鐵、高鐵、自行車站，以及景點等觀光地點                                                                                                                        |
| `tourism`（選用）     | `tdx_search_tourism`                                                                     | 依縣市或名稱查景點、餐飲、旅宿與尚未結束的活動                                                                                                                                                |
| `tourism_ext`（選用） | `tdx_get_tourism_detail`                                                                 | 單一景點、餐飲、旅宿或活動的完整資料：介紹、營業時間、票價、交通與停車；可加查結構化的營業時間或收費                                                                                          |
| `air`（選用）         | `tdx_get_flight_status`                                                                  | 國內機場的即時出入境航班，或依班號查詢；含延誤、取消、航廈與登機門                                                                                                                            |
| `air_ext`（選用）     | `tdx_get_flight_schedule`                                                                | 兩機場間某一天的定期航班（國內線或國際線，一端須為臺灣機場），合併共用班號；可加查機場天氣（METAR）                                                                                           |
| `ship`（選用）        | `tdx_get_ferry_schedule`                                                                 | 臺北、新北、高雄、澎湖的定期船班與渡輪班距；綠島、蘭嶼、小琉球與金門、馬祖的國內航線在 TDX 沒有時刻資料，小三通未納入                                                                         |
| `bus_ext`（選用）     | `tdx_get_taiwan_trip_bus`                                                                | 台灣好行路線資訊與即時到站；台灣好行沒有到站資料的路線改查市區公車                                                                                                                            |
| `rail_ext`（選用）    | `tdx_get_rail_seat_availability`、`tdx_get_train_position`、`tdx_get_metro_service_info` | 臺鐵與高鐵的剩餘座位、臺鐵列車目前位置與延誤、捷運首末班車、班距與站間行車時間                                                                                                                |
| `raw`（選用）         | `tdx_query_raw`                                                                          | 其他工具沒有涵蓋的資料：先用 `search` 找端點，再以 OData 參數查詢，回傳原始 JSON。白名單由 go-tdx 規格產生（401 個端點，排除 Streaming、Shape 與臺鐵 v2）；升級 go-tdx 後執行 `make generate` |

## 開發

```bash
make test               # 離線測試（假的 TDX 伺服器與 testdata/ fixture）
make test-race
make lint
make test-integration   # 呼叫真實的 TDX API，需要 TDX_CLIENT_ID 與 TDX_CLIENT_SECRET
```

整合測試加上 `TDX_RECORD=1` 時，會把真實回應錄製到 `internal/tdxadapter/testdata/recorded/`，離線的 replay 測試（
`TestRecorded`）用它們檢查每個工具在真實格式下都有資料。
