# AiProxy Hub 财务管理

Hub 使用独立的 Python 3.12+ 服务、SQLAlchemy 账本、Waitress 和浏览器原生模块。`serve` 负责收款和管理界面，`watch` 负责同步。两者共用 Hub 自己的数据库。页面从 Hub 读快照，用户打开报表不会触发上游请求。New API 与 Sub2 的余额、用户权益和计费逻辑不由 Hub 修改。

## 核算与核对

统计日按上海时间的 `[00:00, 次日 00:00)` 划分。日收益等于 New API 实际消耗加 Sub2 非管理员 `actual_cost`。按业务约定，两个平台面向用户的消耗单位均按 1 元计算。账号成本 `total_account_cost` 使用 Sub2 原单位，包含管理员的上游请求。收款、手续费、经营支出和退款在现金账单独展示。计算净利润前仍需要成本币种和实际兑换信息。

* New API 读取 `type=2` 的结算日志。余额用已扣额度除以 `QuotaPerUnit`。订阅用已扣额度乘以购买实付，再除以购买时的总额度。请求分组、模型和端点的倍率已经体现在扣费里。分组按当时日志拆分，不重复应用倍率。余额单位沿用本业务固定的 500000 额度约定，接口返回实际配置。历史变更单位前需要分段保存快照。
* 订单、权益、用户和购买快照必须相符。订单与权益时间在同一秒内须双向唯一。虎皮椒跨一秒的记录还须满足相同渠道、开始时间、有效购买快照、成交价和两边额度都一致。虎皮椒支付回执的 `total_fee` 还须相符。新版本主动查单也保存该字段。管理员发放的权益视作赠送，单列为零收入。不能证明实付、缺失额度、周期重置、重复匹配均进入待核对。对一种历史主动查单记录，支付成功但缺少实付字段时，可在「数据核对 → 查看原单」凭真实对账单手工核准。要求支付方流水号、与原单一致的金额和原因。核准与撤销都保留审计，不会发起支付或生成第二笔收入。凭证真实性由核对人负责。原始金额冲突不会被手工核准覆盖。
* Sub2 按同步时的用户角色排除全部 `admin`。历史日用户明细的请求次数和金额合计必须与 `usage/stats` 完全一致。当天 `dashboard/users-ranking` 在一条查询中计算用户明细和全量合计，两者必须相符。该接口最多缓存 5 分钟，超过 50 人导致排名被截断时不会给出不完整的收益总数。上游成本从 `usage/stats` 另取，并列出两份数据的请求数。未识别账号、差异、跨日缺少日终数据、已保存的历史管理员身份发生冲突时，整日收益留空，期间合计和曲线也保留缺口。首次回填时 API 无历史角色时间线，如有历史身份调整须核实。「今日累计」只覆盖页面标出的两端快照时间。源端早已删除的日志无法通过 Hub 复原，回填前先核实保留区间。
* 订阅比例以分数汇总，法币收款以最小货币单位存储，按原币分别列示 USDT、USDC 等资金。汇总展示时才舍入，先把每个用户四舍五入再相加可能相差几分。手工收入需填写实际手续费，未确认时不显示净到账和净流入。退款需关联有效原单且不可超额。仅有月份的历史净收入不拆分到天。未确认归属月份的历史款项不自动分摊。

## API 与凭据

所有上游请求均为固定 HTTPS 主机的 GET，使用系统受信任证书，禁止带令牌跟随重定向。没有 SSH 客户端、业务库账号、跨库 SQL 或浏览器令牌。线上需要的凭据由各服务运行账号读取，放在代码目录外。不要发到聊天、写进命令参数或日志。Hub 的 `HUB_HOME` 设置为 `/var/lib/aiproxy-hub`，目录权限 0700，令牌和签名密钥文件权限 0600，每项单独保存，内容至少 32 个 ASCII 字符且无空白。

| Hub 文件 | 用途 | 对端配置 |
| --- | --- | --- |
| `newapi.token` | `Authorization` 的 Bearer 凭证 | 生产使用独立的只读服务令牌 `hub_` 加 32 个随机字节的小写十六进制编码，New API 仅保存令牌的 SHA-256 十六进制摘要到 `/data/.payment-secrets/hub-read.sha256`，替换或删除后下一次请求生效。也支持超管仅授予 `finance:read` 的个人访问令牌。不能使用模型 Key。可用 `NEWAPI_TOKEN_FILE` 指向专用文件 |
| `sub2.token` | `x-api-key` | Sub2 管理接口令牌。可用 `SUB2_API_KEY_FILE` 指向专用文件 |
| `newapi.key` | New API 回调签名 | New API 的 `/data/.payment-secrets/hub-newapi` 或 `HUB_NEWAPI_WEBHOOK_SECRET` |
| `sub2.key` | Sub2 回调签名，必须独立 | Sub2 的 `/app/data/.payment-secrets/hub-sub2` 或 `HUB_SUB2_WEBHOOK_SECRET` |
| `admin.hash` | 网页登录模式 | 独立管理员 `admin` 的 Werkzeug `scrypt:131072:8:1` 密码散列。仅部署随机高强度口令，原文离线单独保管。轮换后重启 serve 撤销全部会话 |
| `operators.json` | 客户端证书模式 | JSON 对象的键为 Nginx 校验后的客户端证书序列号，值为可区分的操作员名。撤销权限时删除对应项并重启 `serve` |

New API 主机为 `aiproxycode.com`。专用服务令牌只允许 `GET /api/finance/feed/{usage,payments,entries,report}`，不授予个人账号、附件下载或其他权限。个人令牌使用以下原路径。`/api/finance/hub/usage` 按北京时间查询至多 7 天的聚合结算和购买证据，`/api/finance/hub/payments` 每次至多 31 天。两者接收含首尾的 `from`、`to` 日期，保留超管可见性。原财务写入口、原跨平台收款入口和侧栏入口均已撤下。原 `/finance` 页面跳转到 Hub。`/api/finance/entries`、`report`、详情、附件下载和导出只用于历史读取。历史附件和原系统逐笔编辑审计仍存放在原只读档案中。

Sub2 主机为 `sub2api.aiproxycode.com`。使用 `/api/v1/admin/` 下的 `dashboard/stats`、`users`、`dashboard/users-trend`、`dashboard/users-ranking`、`usage/stats` 和 `payment/orders`。分页重复或缺失时停止本轮该来源的同步。已付款订单增加 `hub_receipt` 字段，与回调共用同一份收款数据。链上支付要求实付原币和交易标识，旧接口缺少证据时标记待核实。

两个服务分别向 `https://hub.aiproxycode.com/api/callbacks/newapi` 和 `https://hub.aiproxycode.com/api/callbacks/sub2` POST JSON。以 `X-NewAPI-` 或 `X-Sub2-` 为前缀的 `Timestamp` 和 `Signature` 请求头携带秒时间戳和小写十六进制签名。签名算法为 HMAC-SHA256，输入依次为时间戳、一个换行和原始请求体，时间窗为 300 秒。成功和重复回放均返回 HTTP 200，`success=true` 并带布尔 `data.added`。跨平台独立去重，平台内按订单号和交易号分别加唯一约束，金额等字段冲突返回 409。New API 的普通收款以成功订单中存储的金额和完成时间为准，无独立网关流水时使用业务订单号去重。支付渠道与订单金额若存在差异，以支付对账单为准。余额买订阅、零元虚拟单和充值镜像不会重复入账。Sub2 已付款但关单的特殊记录需核对。自动入账不会执行退款或补发权益。

New API 主节点约每 15 秒扫描近期已成功订单，启动和每 240 轮复查过去 7 天。Sub2 付款提交后异步投递，沿用订单重试任务并使用新的 Hub 投递标记。Hub 每轮更新当天消耗并重新核对支付订单，轮次间隔 300 秒。跨日或重启时复查昨天。源端故障时保留已有快照时间，超过 15 分钟显示上次同步。手动回填可重复执行。两个来源的订阅镜像和已匹配历史收款不会再入一笔账。

## 本地运行

在 `hub/` 内运行。首次执行 `uv sync --frozen` 安装锁定依赖。开发预览仅绑定 `127.0.0.1`，不校验管理证书，使用随机回调密钥。预览会写本地账本，不能把它代理到公网。默认本地目录是 `~/.codex/operations/hub-local`。新建空白试用环境时另设 `HUB_HOME`。

```sh
uv sync --frozen
uv run --frozen python -m aiproxy_hub preview --port 7421
```

## 生产切换清单

1. 取得发布授权后核实当前业务机和实际运行镜像，记录可回退的镜像摘要、Nginx 配置、回调配置和业务基线。分别备份账本及支付相关数据。确认 Hub 域名由管理员手动配置，TLS 证书已就绪，登录材料受限保存。禁止在业务库的连接串上启动 Hub。
2. 将 `hub/` 独立部署到 `/opt/aiproxy-hub`，在此目录执行 `uv sync --frozen --no-dev`。服务用户和组为 `aiproxy-hub`。准备 `HUB_HOME` 和以上凭据。默认使用该目录内的独立 SQLite WAL 账本。要使用独立 PostgreSQL 或 MySQL，可在权限受限的 `/etc/aiproxy-hub/env` 中提供 `HUB_DATABASE_URL`，使用 `postgresql+psycopg` 或 `mysql+pymysql` 驱动。备份 SQLite 时用在线 backup API，不能只复制活跃的主文件。
3. 部署 `deploy/aiproxy-hub@.service`，让 Nginx 工作进程可访问 `/run/aiproxy-hub/hub.sock`，不可读取数据目录。生产在 `/etc/aiproxy-hub/env` 设 `HUB_AUTH=password`，使用 `deploy/hub.browser.conf` 和 Certbot。会话仅在单进程内存保存，30 分钟不活动或 8 小时后失效，退出立即失效。可选的独立双向证书模式使用 `deploy/hub.nginx.conf` 和 `operators.json`，不设上述环境变量。仅选一种模式。验证 `nginx -t` 后启动 `aiproxy-hub@serve`，核实匿名报表访问和无效回调均被拒绝、认证通过后可访问。先不向业务用户开放空站。
4. 在两端原始订单都可回放的条件下切换。先更新 Sub2 指向 Hub，再更新 New API，确认每一端新接口可用。停止原财务手工写入后用以下命令迁入历史账本和收款，再回填实际可追溯的消耗区间。以下时间仅为本轮快照示例，实际切换时将结束日期扩到切换日，长期历史按每段不超过 366 天执行。`--legacy` 从 2026 年 4 月起拉取原账本，保留原账本从 2026 年 11 月 1 日起以原单核对收款的边界。付款匹配不会把月度历史净收重复计为每日收款。

```sh
export HUB_HOME=/var/lib/aiproxy-hub
.venv/bin/python -m aiproxy_hub reconcile --legacy
.venv/bin/python -m aiproxy_hub sync --start 2026-11-23 --end 2026-12-22
.venv/bin/python -m aiproxy_hub reconcile
```

5. 用同一服务账号和数据库配置启动 `aiproxy-hub@watch`。复核逐日请求数、金额、管理员、订单数、作废与退款、原币和月度净收。刷新两次确认幂等。抽查两个来源自然产生的真实成功订单，确认旧端点已无流量，禁止制造重复支付。检查待核对清单和精确到分的差异后开放管理入口。
6. 独立 SQLite 模式下以 0700 创建 `/var/backups/aiproxy-hub`，安装 `deploy/aiproxy-hub-backup.{service,timer}` 并启用计时器。逐小时在线备份和校验，保留 48 小时及 32 天内的 UTC 零点副本。凭据另行保管，同机备份无法防范整机故障。
7. 回退只回滚相关应用镜像、反代和限定配置。保留 Hub 与两端最新业务数据、原始订单和审计。切换期间已产生的收款以订单 ID 重放核对，不再次履约。不要通过整库覆盖回退。

## 验证

在独立的本地测试库中运行。`HUB_TEST_MYSQL` 和 `HUB_TEST_PG` 要求目标为本机专用空库，库名前缀 `aiproxy_hub_matrix_`。测试结束会删除这些测试库里的 Hub 表。Go 矩阵的连接变量为 `AUDIT_MYSQL_DSN`、`AUDIT_POSTGRES_DSN`、`TEST_MYSQL_DSN` 和 `TEST_POSTGRES_DSN`，指向独立测试实例。不可配置线上连接。

```sh
# hub/
uv run --frozen ruff check aiproxy_hub tests
uv run --frozen pytest -q
# new-api/
go test ./controller ./model ./service ./router -run 'Test(LogActualCostDatabaseMatrix|Finance|Hub|AccessTokenRoute|Hupijiao)' -count=1 -v
go build .
# new-api/web/
./node_modules/.bin/tsgo -b
bun run build
# sub2api/backend/
go test -tags unit ./internal/service ./internal/handler/admin -run 'Test(AdminHub|SanitizeAdminPayment|Hupijiao|SendFinance|BEpusdt|Payment.*Finance)' -count=1
go build ./cmd/server
```

本地验证使用 Python 3.12.9、SQLite 3.51.2（Hub）与 3.50.4（New API）、MySQL 8.4.11、PostgreSQL 15.17。检查单库、分离日志库、旧订单、重复初始化、并发去重、授权和过期、签名及重放、凭证补核与撤销、手续费和退款限制。Nginx 本地临时证书验证了代理至 Unix socket 的读取权限和两种签名回调。安全检查参考 OWASP ASVS 5.0.0 的 API、认证、授权和安全通信章节，以及 OWASP Authentication、Session Management、Cross-Site Request Forgery Prevention 和 REST Security Cheat Sheets。网页模式另测同源登录、无效口令、会话撤销、空闲和绝对时限。上线时还要核验线上令牌权限、正式证书链、域名和实际生产回调。
