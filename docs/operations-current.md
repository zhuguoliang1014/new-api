# 当前生产环境与运维手册

核查日期：2026-12-03。此文只保留当前入口；历史记录按需检索 `.agents/history/operations-before-20261203.md`，其中旧IP、旧版本、旧定时任务不能作为当前操作依据。

## 主机与入口

| 用途 | 本机SSH | 当前地址/行为 |
| --- | --- | --- |
| 唯一生产写入端 | `ssh aiproxy-main`（`aiproxy-next`相同） | **187.52.42.107:22**；New API/sub2api及两套PG/Redis、业务文件、TLS、代理 |
| 三网入口 | `ssh aiproxy-us` | 189.105.112.94；Nginx直接转187:443，保留Host/客户端IP/SSE/WSS |
| 旧生产机 | `ssh aiproxy-previous` | 154.36.168.222；旧业务停用，只保留旧IP转发/证书拉取/SSH |
| 异地备份 | `ssh aliyun` | 8.141.100.180；从187拉取两库与恢复材料 |
| 国内入口 | `ssh search` | 1.14.65.7；已有入口经189转187 |

未明确指定历史主机时，“服务器、美国服务器、newapi、sub2、数据库、日志”均从187查询。先用 `ssh -G aiproxy-main` 确认HostName。不要使用上次迁移中会重映射别名的 `ops.py`。

DNS：`aiproxycode.com`、`www`、`us`、`sub2api`指187；`api`指189。用户手动管理DNS。旧域名兼容与HK转发按已有配置保留，不把旧入口当数据库来源。

## 应用和数据

| 服务 | 容器 | 配置/数据 | 本地端口 |
| --- | --- | --- | --- |
| New API | `new-api` | `/root/new-api/docker-compose.yml`；`/root/new-api/data`；`/root/new-api/logs` | 3001 |
| New API PG | `postgres` | `/root/newapi-migration/newapi-pgdata`；数据库 `new-api`，角色 `root` | 容器内5432 |
| New API Redis | `redis` | `/root/new-api/redis_data` | 容器内6379 |
| sub2api | `sub2api` | `/opt/sub2api/docker-compose.yml`；`/opt/sub2api/data` | 8089 |
| sub2api PG | `sub2api-postgres` | `/root/newapi-migration/sub2api-pgdata`；数据库/角色 `sub2api` | 容器内5432 |
| sub2api Redis | `sub2api-redis` | `/opt/sub2api/redis_data` | 容器内6379 |

**`newapi-migration`目录现在存放生产库，不能按名称删除。** 当前两个PG还有指向迁移恢复目录中pgpass的只读挂载，不要整目录删除。配置/环境仅从受限文件读取，不打印凭据。

New API迁移时revision为`327957c35dce1dc332ffe1e49f05fa6b202701fb`；后续以线上实际镜像/revision为准，未发布本地草稿。

sub2api基础0.2.24镜像曾被容器内更新。迁移时实际运行镜像为`sha256:4f31bdb1256a19bc88e7bb0a9469c664dacfd8bc0bf95ccc3323728d31e96160`，程序SHA256为`7fe6f0f2a92846434c497df1d06199f9b4e2834cdca91ed4acd60030c4693d5e`。恢复材料：

- `/opt/sub2api/runtime/active-sub2api.tar.zst`
- `/opt/sub2api/runtime/active-sub2api.json`
- `/opt/sub2api/runtime/RESTORE-ACTIVE-SUB2API.md`

不能只按旧0.2.24标签重建，也不能加回历史程序覆盖挂载。升级另行明确版本/digest并验证。

## 常用只读检查

```sh
ssh -G aiproxy-main | awk '$1 == "hostname" {print $2}'
ssh aiproxy-main 'docker ps --format "{{.Names}} {{.Status}}"'
ssh aiproxy-main 'docker inspect --format "{{.Name}} {{.Image}} restarts={{.RestartCount}}" new-api sub2api'
ssh aiproxy-main 'docker exec postgres psql -U root -d new-api -Atqc "select pg_is_in_recovery();"'
ssh aiproxy-main 'docker exec sub2api-postgres psql -U sub2api -d sub2api -Atqc "select pg_is_in_recovery();"'
ssh aiproxy-main 'sysctl net.ipv4.tcp_congestion_control net.core.default_qdisc'
```

当前两个PG都是主库，`pg_is_in_recovery()`应为`f`。正式查询/写入先核对表结构、范围，必要时只读事务。不得用旧154/189全库覆盖新机。

健康检查：主站HTTPS `/api/status`预期200；sub2api HTTPS `/health`预期200。`us`和`api`是API专用入口，管理接口`/api/status`返回404属于正常；无Key的`/v1/models`返回401可验证路由，但不能代替已授权的端到端生成验收。不得为检查随意发付费生成或支付请求。

## 主机设置、发布与备份

- SSH密钥登录已验证；密码和键盘交互禁用，root仅公钥。原SSH来源/forced-command限制保留。
- BBR已启用：`net.ipv4.tcp_congestion_control=bbr`、`net.core.default_qdisc=fq`；持久配置`/etc/sysctl.d/99-aiproxy-bbr.conf`，模块配置`/etc/modules-load.d/aiproxy-bbr.conf`。无需重启业务。
- 手机代理在187的18388 TCP/UDP，`shadowsocks-rust`；口令只读受限配置，不写文档。
- GitHub `zhuguoliang1014/new-api` 的部署SSH_HOST指187。push main自动构建并部署本次digest/revision，仅更新应用镜像，保留pull_policy never与并发/顺序锁；不得擅自push或手工重复部署。详情见 `docs/deployment/automatic-production-deploy.md`。
- 阿里云每小时05分从187获取两库及恢复材料到同一Restic快照；失败10分钟后补跑。持续异常告警一次，恢复通知一次；90分钟无完整快照/容量/恢复异常仍检测。保留24小时/14日/8周/6月恢复点，每周日03:35隔离恢复；原00:30独立导出已停。仓库`/var/backups/aiproxy-restic`，原历史归档保留。
- 新187负责证书续期；189/154通过受限只读授权拉取所需证书。不要重开旧业务/数据库/旧备份任务。

## 迁移、清理与证据

以后严格按 [核心先行迁移规范](deployment/server-migration-runbook.md) 执行。完整业务库、全部用户历史记录、作品和附件先迁入并验证，短窗口追平最终增量后才放行；仅P2离线备份、系统归档和重复深度审计可后补，绝不开放空站或缺历史数据的站点。

2026-12-03迁移报告：`/Users/zhuguoliang/.codex/operations/server-migration-20261203/report.md`；恢复材料在187 `/root/upgrade-recovery/server-migration-20261203/`。迁移后新机账本唯一权威，回退仅应用/限定配置，迁回旧硬件要以新机最新数据再迁移。

2026-12-03收尾已清理停止的验收容器、隔离网络、验收数据库/文件副本、旧rehearsal库、失败初始备份及npm/apt包缓存，释放约15.85GiB。生产六容器未重建/重启，业务库、作品、历史部署备份和镜像均保留。删除清单/容器快照：新机`/root/upgrade-recovery/server-maintenance-20261203T102736Z/`；本机`/Users/zhuguoliang/.codex/operations/server-maintenance-20261203/`。

## USDT 收款（2026-12-08）

- BEpusdt 服务位于187 `/opt/bepusdt`，容器仍仅绑定本机18085端口；公网入口 `https://bepusdt.aiproxycode.com` 由独立Nginx站点反代，HTTP自动转HTTPS，原后台安全入口及账号鉴权保留。Let’s Encrypt证书由现有certbot.timer及Nginx续期hook维护。New API原 `/_payments/bepusdt/api/v1/order/create-transaction` 精确受限入口保留。后台安全入口与账号存放于本机受限目录 `~/.codex/operations/bepusdt-access/登录信息.txt`；域名上线备份和限定回退脚本位于187 `/root/upgrade-recovery/bepusdt-public-20261208T113327Z/`。
- New API使用 `/opt/bepusdt/credentials/new-api.env`（0600）注入配置。`CHAIN_USDT_ENABLED` 控制新订单；暂停时保留 `CHAIN_USDT_BSC_RPC_URL` 供旧订单继续对账。令牌、RPC凭据和扩展公钥均不进入Git。
- 链上U支付支持 BSC、Ethereum、Polygon PoS 的USDT/USDC，余额充值及订阅中选择U支付。新订单使用 `CHAIN_USDT_EVM_ADDRESS` 固定商户地址，BEpusdt钱包管理按币种/网络登记同一地址；不再生成独立收款地址或依赖分支公钥。单笔0.001–1000、三位小数、30分钟；同额冲突按0.01增加、累计最高0.10，超出拒绝创建。账号同时最多一笔待付，24小时最多五笔未成功订单。TRON仍需独立固定地址，未配置则禁用；生产不显示模拟收款地址。
- 入账额度按CoinGecko USDT/CNY行情除以本站实时人民币充值单价（含充值分组倍率）计算，生成订单后锁定。报价缓存一分钟，行情超过五分钟或获取失败时停止新单，不影响旧单结算。旧 `CHAIN_USDT_USD_PER_USDT` 固定汇率不再使用。
- BEpusdt签名通知只提前扫链，实际入账由New API核验对应网络最终确认块、USDT合约、地址和金额后原子完成；重复回调不重复入账，错额/迟到/多付进入人工核对。地址自动追踪24小时，之后转账需人工核实。
- 2026-12-08发布前回执及限定配置恢复材料见本机受限运维目录 `~/.codex/operations/usdt-release-20261208/`；没有执行真实资金转账；固定商户地址收款不需要子地址归集，首次小额实付仍需验收。
