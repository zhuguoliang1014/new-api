# 每日动态奖池抽奖活动方案（实施定稿）

> **当前状态**：已完成本地前后端实现与单元/构建验证（未提交、未推送、未部署线上）。正式上线前需在真实 MySQL / PostgreSQL 环境补跑三数据库迁移与读写验证。
>
> *说明：文档中出现的金额、比例与概率示例仅为默认配置参考，实际数值均以后台配置与线上套餐原价为准，不在业务代码中写死。*

---

## 一、活动定位与最终拍板规则

### 1.1 核心目标
- **正向循环**：将每日奖池总额与昨日全站真实净消耗挂钩，同时按用户昨日真实消耗划分档位提升中奖率。
- **公平防套利**：统一采用「现金等值消耗」口径，剔除赠送余额、0 元订阅、管理员绑定及抽奖所得订阅的消耗，避免循环刷奖。
- **成本可控与灰度安全**：金额全链路以整数内部额度（quota）存储、采用多级降级兜底、双桶次数管理、单用户动态奖品日上限，并默认仅对管理员开放页面入口。

### 1.2 已确认核心规则

| 规则项 | 定稿口径 | 后台可配置性 |
| :--- | :--- | :--- |
| **消耗核算口径** | **现金等值**：永久余额消耗 ×1；赠送余额消耗 ×0；实付订阅按购买快照 `purchasedUnitValue / balanceUnitPrice` 折算；管理员绑定/抽奖/0 元订阅 ×0；退款按对应比例冲减**原扣费日**（若某历史日新汇总表无任何记录，则自动冷启动兜底读取 `LOG_DB` 实际净消耗——扣除 `LogTypeRefund` 退款并剔除免费/管理员/抽奖订阅，且历史日结果带 5 分钟内存缓存；若上线当天盘中已有部分汇总记录，次日不会触发回退） | 固定口径 |
| **统一时区** | `UTC+8`（`Asia/Shanghai`） | 固定 |
| **每日开放节奏** | `00:00:00–00:04:59` 结算锁定期禁止抽奖；`00:05` 主节点自动生成当日奖池快照；**`06:00` 开放用户抽奖**（`00:05–06:00` 管理员可提前查看当日奖池分布，且在首抽前允许重算） | 开放时间 `draw_start_hour` / `draw_start_minute` 可配置（不早于 `00:05`） |
| **未抽完库存处理** | 当日未抽完的**整份奖品库存作废**；仅生成奖池时不足最小面额的**零头**滚存到次日 | 固定口径 |
| **每日抽奖次数** | 昨日现金等值消耗达到基础门槛（T1 及以上）的用户，今日自动发放 **`daily_quota`（默认 +1 次）**，当日 `23:59:59 UTC+8` 清零 | 各档位门槛与发放次数可配置 |
| **双桶次数机制** | `daily_quota`（当期桶，优先扣减）+ `bonus_quota`（长效/N 天有效桶，来源为实付充值/订阅赠次、订阅套餐自带 `lottery_draws`、管理员定向补发、懒加载全员批次），避免晚间充值跨零点被秒清零（套餐级 `lottery_draws` 优先于全局订阅赠次规则，不叠加发双份；覆盖易支付/虎皮椒/Stripe/Creem/链上订阅；抽奖中得的订阅不触发赠次） | 赠次条件与有效天数可配置 |
| **两步中奖概率** | Step 1 综合中奖率 = `min(基础 + 档位索引 × 档位步长 + 当日已抽 × 连抽步长, 概率上限)`；默认 **基础 30%**、**每升一档 +5%**、**连抽加成 0%**、**上限 70%**；Step 2 在仍有库存且未触发单日上限的奖品中按 `weight × remaining_qty` 加权抽取 | 全部参数均可在后台配置 |
| **单用户动态奖品日上限** | 同一用户单日最多中得动态高价值奖品 `1` 次（达到后自动只在固定奖品中抽取） | `dynamic_win_limit_daily` 可配置（`0` 为不限） |
| **单奖品资格门槛** | 每个奖品可独立设置前一日净现金消耗门槛（`min_yesterday_cash_quota`，默认 `0` 不限）与是否禁用赠送次数抽中（`exclude_bonus_draw`，默认 `false` 允许）；未达标或使用 `bonus_quota` 时自动从 Step 2 候选池剔除 | 后台「奖品配置」逐项可配 |
| **赠送余额有效期** | 复用现有 `GiftQuota` 体系，**固定 30 天有效期**（`GiftQuotaLifetime`），唯一幂等键防重发 | 沿用系统统一策略 |
| **剔除名单（`exclude_user_ids`）** | 默认为空 `[]`；**仅在奖池核算时剔除对应用户的消耗**，不阻止其参与抽奖 | 后台可配置 |
| **入口位置与可见性** | 用户端位于**左侧主侧边栏一级菜单**（`/lottery`）；管理端为独立菜单（`/lottery-admin`）。页面可见性默认 **`admin_only`（仅管理员可见）**，可随时切换 `all_users`（全员可见）或 `disabled`（下线） | 后台实时热切，前后端双重生效 |

---

## 二、奖池生成与降级兜底算法

每日 `00:05 UTC+8` 由主节点定时任务调用 `GenerateLotteryPoolForDate` 生成快照（`period_date` 唯一键防重，若节点晚启自动补偿生成）：

### 2.1 预算公式
$$\text{初始奖池} = \lfloor \text{昨日净现金等值消耗（排除剔除名单）} \times \text{pool\_ratio} \rfloor_{0.01}$$
$$\text{钳位后奖池} = \text{clamp}(\text{初始奖池},\ \text{min\_pool\_quota},\ \text{max\_pool\_quota})$$
$$\text{今日可用总预算} = \text{钳位后奖池} + \text{昨日滚存零头}$$

### 2.2 四步分配顺序
1. **Step 1 动态奖品（成本降序）**：为保证动态奖品不挤占固定保底，仅使用 `available = max(remaining - floorNeed, 0)` 计算 `min(max_quantity, available // cost_value)`；预算不足自动部分投放或跳过并记录原因日志。
2. **Step 2 固定保底（`min_quantity`）**：
   - 预算充足：全额锁定所有保底份数。
   - 预算不足且 `allow_subsidy = true` 且缺口 `<= max_subsidy_quota`：记录补贴垫资并全额锁定。
   - 否则：按面额**升序**逐档降级满足（优先保小面额普惠），不报错、不产生负库存。
3. **Step 3 弹性扩容**：剩余预算按启用固定奖品的 `budget_ratio` **自动归一化**后拆解为额外份数。
4. **Step 4 零头贪心补齐与滚存**：按面额降序尽量凑整补齐，最终不足最小面额的零头写入 `next_carryover_quota` 滚存次日。

### 2.3 对账守恒公式
$$\text{期初总预算} + \text{补贴垫资} = \text{已发固定成本} + \text{已发动态成本} + \text{剩余/作废库存成本} + \text{次日滚存零头}$$
管理面板实时展示对账差额（`reconciliation_diff`），正常恒为 `$0`。

### 2.4 无动态奖品优雅降级与状态区分
- **未投放（`has_dynamic_prizes = false`）**：前端隐藏稀缺权益区，展示 `banner_notice` 提示文案并高亮当日最高面额固定奖品（标注「今日加量」）。
- **已抢光（`has_dynamic_prizes = true` 且 `remain_qty = 0`）**：保留展示动态奖品卡片并打上「今日已抢光」角标。

---

## 三、数据模型与核心代码映射

### 3.1 新增数据表（接入 `model/main.go` `AutoMigrate`，兼容 SQLite / MySQL / PostgreSQL）

| 表名 / 模型 | 职责 |
| :--- | :--- |
| `lottery_daily_consumptions` | `(period_date, user_id)` 唯一键，记录用户每日钱包实付消耗与订阅现金等值消耗 |
| `lottery_configs` | 单例全局配置（可见性、开放时间、奖池比例/上下限、补贴、剔除名单、概率参数、4 档位、订单赠次规则） |
| `lottery_prizes` | 动态/固定奖品模板（含 `release_schedule_json` 二期平滑释放预留字段） |
| `lottery_daily_pools` | 每日奖池快照、补贴、滚存、降级文案与配置快照 JSON |
| `lottery_daily_pool_items` | 当日进池奖品库存明细（总量/已发/剩余、权重、分配说明、二期平滑释放预留） |
| `lottery_user_quotas` | 用户当期桶 `daily_quota`、今日已抽次数、今日已中动态奖品数 |
| `lottery_bonus_buckets` | 长效/N 天有效期赠送桶，带唯一 `idempotency_key` |
| `lottery_global_batches` / `lottery_global_batch_claims` | 管理员懒加载全员赠送批次与防重领取记录（支持近 N 天活跃、历史付费、最大人数上限与有效天数） |
| `lottery_draw_records` | 不可变抽奖流水（唯一幂等键 `lottery_{date}_{uid}_{seq}`、命中率快照、发放引用） |

*另有既有表小改动*：`WalletGiftAllocation` 增加 `CreatedAt` 字段，用于跨零点钱包退款按原扣费日冲减。

### 3.2 关键代码位置
- 后端模型与核心引擎：[model/lottery.go](file:///Users/zhuxiqiang/Documents/GitHub/new-api/model/lottery.go)、[model/lottery_consumption.go](file:///Users/zhuxiqiang/Documents/GitHub/new-api/model/lottery_consumption.go)、[model/lottery_pool.go](file:///Users/zhuxiqiang/Documents/GitHub/new-api/model/lottery_pool.go)、[model/lottery_draw.go](file:///Users/zhuxiqiang/Documents/GitHub/new-api/model/lottery_draw.go)
- 定时任务与中间件：[service/lottery_task.go](file:///Users/zhuxiqiang/Documents/GitHub/new-api/service/lottery_task.go)、[middleware/lottery.go](file:///Users/zhuxiqiang/Documents/GitHub/new-api/middleware/lottery.go)
- 控制器与路由：[controller/lottery.go](file:///Users/zhuxiqiang/Documents/GitHub/new-api/controller/lottery.go)、[controller/lottery_admin.go](file:///Users/zhuxiqiang/Documents/GitHub/new-api/controller/lottery_admin.go)、[router/api-router-local.go](file:///Users/zhuxiqiang/Documents/GitHub/new-api/router/api-router-local.go)、[middleware/access_token_routes.go](file:///Users/zhuxiqiang/Documents/GitHub/new-api/middleware/access_token_routes.go)
- 计费与订单钩子（均包裹在 GORM savepoint 内，不阻塞主链路）：
  - 钱包扣费与跨零点退款冲减：[model/gift_quota.go](file:///Users/zhuxiqiang/Documents/GitHub/new-api/model/gift_quota.go)（仅 `requestID != ""` 的真实 API/任务扣费记账；管理员手动扣余额与余额购订阅固定传 `false`）
  - 订阅扣费/结算/退款、CNY 汇率换算赠次、`GrantLotterySubscriptionTx`（`source = "lottery"`，跳过限购且后续消耗记 0）：[model/subscription.go](file:///Users/zhuxiqiang/Documents/GitHub/new-api/model/subscription.go)
  - 充值完成赠次：[model/topup_referral.go](file:///Users/zhuxiqiang/Documents/GitHub/new-api/model/topup_referral.go)
- 前端模块与路由：[web/src/features/lottery/](file:///Users/zhuxiqiang/Documents/GitHub/new-api/web/src/features/lottery/index.tsx)、[web/src/features/lottery-admin/](file:///Users/zhuxiqiang/Documents/GitHub/new-api/web/src/features/lottery-admin/index.tsx)、[lottery/index.tsx](file:///Users/zhuxiqiang/Documents/GitHub/new-api/web/src/routes/_authenticated/lottery/index.tsx)、[lottery-admin/index.tsx](file:///Users/zhuxiqiang/Documents/GitHub/new-api/web/src/routes/_authenticated/lottery-admin/index.tsx)

---

## 四、API 清单、权限与审计日志

### 4.1 用户端接口（`UserAuth` + `LotteryAccessAuth`）
| 方法与路径 | Scope | 说明 |
| :--- | :--- | :--- |
| `GET /api/lottery/pool/today` | `wallet:read` | 当日奖池、无动态奖品降级字段、开放状态与规则公示参数 |
| `GET /api/lottery/me` | `wallet:read` | 个人昨日消耗、档位进度、双桶次数（懒加载当日发放与全员批次）、个人记录与脱敏中奖播报 |
| `POST /api/lottery/draw` | `wallet:write` | 维护期/开放时间拦截 + 原子扣次 + 两步判定（Step 2 并发抢空自动重试剩余有库存奖品）+ 幂等发奖 |

### 4.2 管理员接口（`AdminAuth`）
| 方法与路径 | Scope | 说明 |
| :--- | :--- | :--- |
| `GET /api/lottery/admin/config` | `billing:read` | 读取全局配置与参考余额单价 |
| `PUT /api/lottery/admin/config` | `billing:write` | 保存配置与可见性（写审计日志 `lottery.config_updated`） |
| `GET /api/lottery/admin/prizes` | `billing:read` | 奖品模板列表 + 线上订阅套餐原价参考折算 |
| `POST / PUT / DELETE /api/lottery/admin/prizes` | `billing:write` | 奖品增删改；动态赠送余额 `cost < face` 必须二次确认（写审计日志） |
| `GET /api/lottery/admin/pools/today?period_date=` | `billing:read` | 查看当日或指定历史日期的奖品分布、预算/权重占比与对账明细 |
| `GET /api/lottery/admin/pools` | `billing:read` | 历史每日奖池快照列表 |
| `POST /api/lottery/admin/pools/generate` | `billing:write` | 手动生成或首抽前强制重算指定日期奖池（写审计日志） |
| `POST /api/lottery/admin/pools/simulate` | `billing:read` | 交互式预算试算（不落库） |
| `POST /api/lottery/admin/grants/user` | `billing:write` | 定向补发用户 `bonus_quota`（写审计日志） |
| `GET / POST / PATCH /api/lottery/admin/batches` | `billing:read/write` | 懒加载全员批次查询、创建（含有效天数）、启停（写审计日志） |
| `GET /api/lottery/admin/records` | `billing:read` | 分页抽奖流水（支持日期、用户、仅中奖筛选） |

*路由守卫与状态同步*：`/api/status` 返回 `lottery_visibility`，用户端 `/lottery` 路由 `beforeLoad` 异步优先通过 `context.queryClient.ensureQueryData(statusQueryOptions)` 获取最新可见性，避免管理员热切开放后因旧 `localStorage` 缓存误拦 403。

### 4.3 后台「抽奖管理」五大 Tab
1. **当日奖池分布**：日期选择器（支持复盘任意历史日）、KPI 卡片、对账差额徽章、堆叠预算分布条、奖品分配/库存/有效权重明细表、降级日志、预算试算器、首抽前重算。
2. **配置与可见性**：顶部醒目可见性切换卡片（二次确认）、开放时间、奖池公式、补贴、剔除名单、概率参数（基础/档位步长/上限/连抽步长）、动态档位编辑（稳定本地 `_id` 防失焦）、订单赠次规则。
3. **奖品配置**：动态（关联线上套餐自动带出 `price_cny` 参考折算成本 / 限量赠送余额低价二次确认）与固定奖品 CRUD、占比偏离 100% 提醒。
4. **次数发放与批次**：定向补发（支持按用户名、邮箱或 ID 搜索启用用户） + 创建懒加载全员批次（含有效天数、活跃天数门槛、付费门槛、最大人数上限）。
5. **历史与流水**：历史每日奖池快照表 + 分页抽奖记录表。

---

## 五、防漏洞加固点（Review 已落地）
- **防非 API 扣费误计**：管理员 `DecreaseUserQuota` 与余额购订阅均不计入现金等值消耗。
- **防首次并发漏记**：`AddLotteryDailyConsumptionTx` 对唯一索引冲突自动在 savepoint 内重试一次锁定更新。
- **防抢最后 1 份误判未中奖**：Step 2 扣库存 `RowsAffected == 0` 时移除已耗尽奖品并在剩余候选中重抽。
- **防跨零点退款刷消耗**：钱包与订阅退款/结算退差额均按原扣费时间戳冲减对应日期。
- **防非 CNY 订单赠次阈值错误**：充值与订阅统一按支付渠道汇率换算为 CNY 后再比对赠次门槛。
- **防热切换 403 与表单失焦**：路由守卫实时读 status 查询缓存；档位列表使用稳定本地 `_id` 作为 React `key`。
- **合规公示完整**：规则弹窗动态展示当期奖池、库存、30 天赠余有效期，并在开启 `draw_count_bonus_step > 0` 时动态公示连抽加成。

---

## 六、验证状态与灰度上线建议

### 6.1 本地验证结果
- **后端**：
  - `go test ./model -run "TestLottery|TestGiftQuotaDatabaseMatrix|TestTopUpReferral" -v`：**PASS**（覆盖 TC-01~TC-05/TC-07、时间窗口、概率上下限、混合扣费与跨零点退款、订阅折算与抽奖订阅归零、防呆校验、双桶优先级、动态上限、首抽后禁重算、并发插入重试、汇率换算、二期字段校验、重复 `AutoMigrate` 幂等）
  - `go test ./router -run TestAccessToken -v`：**PASS**
  - `go test ./controller ./middleware ./service`：**PASS**
  - `go build ./...`：**PASS**
- **前端（`web/`）**：
  - `bun check -b`：**PASS**（1,820 文件 0 错误）
  - `bunx oxlint`（lottery 相关文件）：**PASS**（0 warnings, 0 errors）
  - `bun run format:check` & `copyright:check`（lottery 相关文件）：**PASS**
  - `bun run test`（lottery 与侧栏可见性 3 文件 / 28 用例）：**PASS**
  - `bun run build`：**PASS**（`Startup JS/CSS: 513.0 / 650 KiB gzip`）
- **三数据库验证缺口**：本机已验证 **SQLite 3.50.4**；真实 MySQL 与 PostgreSQL 实例因本地无可用环境尚未执行矩阵测试，发布前建议在预发/CI 环境补跑一次。

### 6.2 推荐灰度上线顺序
1. 合入发布后保持默认 **`admin_only`**，系统自动开始积累真实的 `lottery_daily_consumptions` 数据。
2. 在「抽奖管理 → 奖品配置」配置线上真实奖品（订阅奖品确认参考折算成本，固定奖品核对保底份数与占比）。
3. 核对并按需填写 `exclude_user_ids`（内部测试号/异常号）。
4. 次日 `00:05` 自动生成奖池后，在 `00:05–06:00` 核对当日奖品分布、降级日志与对账差额（应为 `$0`）。
5. `06:00` 后使用管理员账号实测抽奖、规则公示弹窗、余额入账（30 天有效期）与流水记录。
6. 确认无误后在「配置与可见性」一键切换为 **`all_users`** 正式开放；如遇异常可随时切回 `admin_only` 或 `disabled` 秒级止损。

### 6.3 二期演进预留
- 基于已预留的 `release_schedule_json` / `LotteryReleaseSlot` 实现分时段平滑释放配额，防止大奖集中在开奖早期被抽光。
- 运营预算试算器与异常风控告警（单日高额发放/对账差异告警）。
