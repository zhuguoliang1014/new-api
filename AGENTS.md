# AGENTS.md — new-api

## 当前服务器（2026-12-03 起生效）

- 提到“服务器／美国服务器／生产／newapi／new-api／sub2／sub2api／数据库／日志”而未指定历史主机时，默认查询 **187.52.42.107**，本机执行 `ssh aiproxy-main`；`aiproxy-next` 也是该主机。每次先核对 SSH 实际目标及线上状态。
- **187 是唯一生产写入端**：New API、sub2api、两套 PostgreSQL/Redis、作品、Nginx/TLS、手机代理均在此。应用版本、配置、用量和余额以新机实时结果为准。
- `aiproxy-us` = **189.105.112.94**，仅三网 Nginx 入口，直接转发 **187:443**。仅排查入口时查询；不是业务数据库来源。
- `aiproxy-previous` = **154.36.168.222**，旧业务已停，仅旧 IP 转发与证书拉取。禁止重新启动旧业务写入或用其旧库覆盖187。香港也是历史入口；不要从历史记录推断其仍为生产。
- DNS：`aiproxycode.com`、`www`、`us`、`sub2api` →187；`api` →189。DNS 由用户手动修改。
- 常用路径、健康检查、备份与实际 sub2api 运行镜像说明见 [当前运维手册](docs/operations-current.md)。**所有迁移先读[迁移规范](docs/deployment/server-migration-runbook.md)**，先迁完整业务数据并验证原用户可读，再切换；仅离线备份/旧镜像等非业务资料后补，用户历史日志和作品不得后补。

## 操作与授权

- sub2api 的业务查询、配置与写后核验统一调用 `https://sub2api.aiproxycode.com/api/v1/admin/`，通过 `ssh aiproxy-main` 在生产机发起 HTTPS 请求，并通过标准输入传递 `x-api-key` 请求头。本机凭据位于 `~/.codex/operations/sub2api-admin/api-key`，仅当前用户可读。只读连通性检查使用 `GET /api/v1/admin/dashboard/stats`。
- 能通过数据库和服务端完成的查询、修改、核验直接使用 SSH/数据库。写前核对范围并保留适当备份及限定恢复方式，写后验证实际数据和缓存。
- 开发和验证先本地完成；提交、合并、push、发布需用户当次明确授权。推送 main 自动部署，不能作为测试步骤。保留用户未提交改动。
- 线上账本和作品持续写入后，回退只回应用或限定配置，保留最新数据；不整库覆盖，不重复付款、生成、扣费或补赠。
- 凭据仅存受限运维目录；SSH 私钥、密码、数据库口令、Key、支付密钥、会话、完整代理链接不得进入 Git/普通文档/日志。
- 用户侧资源名称采用中性用途，不含 PandaTK、Krill 等供应商名称；标准模型/路线名称保留。
- 历史命令可能固化旧地址。迁移前遗留 `ops.py` 会将 `aiproxy-main` 重映射到旧154，**不得作为当前查询入口**。

## 开发入口

- Go/Gin/GORM 后端，React19/TypeScript/Rsbuild/Tailwind 前端。根模块与 tokenkit 的 Go 版本、relaykit 的 Go 版本以各自 go.mod 为准，前端使用 Bun。
- 实现、修改或评审代码前，读 [.agents/rules/development.md](.agents/rules/development.md)：保留完整 Go/JSON、三数据库兼容、鉴权安全、测试、插件、项目身份、PR/Issue 规范。纯运维不用加载。
- 涉及计费、用量、预扣/结算/退款、影响价格的请求字段或插件计费元数据，**先完整读取 [.agents/rules/billing.md](.agents/rules/billing.md)**。
- 前端先读 `web/AGENTS.md` 和项目 `shadcn-ui` 技能并检查已有业务组件；涉及任何 UI 文案/翻译键先读 `i18n-translate` 技能。
- relaykit/tokenkit 保持独立构建；相关修改分别执行 `GOWORK=off go build ./...`。数据库行为修改必须用真实 SQLite/MySQL/PostgreSQL 验证。

## 必须保留的业务边界

- [当前业务约定](.agents/rules/business-current.md)按涉及的功能加载：订阅购买快照、分组/端点计费、30分钟订单过期、图片断线领取、公告、返利与财务。本地草稿不等于已部署。
- 2026-12-02 订阅 `allowed_groups/group_billing_rules` 改造仍属本地实现、未发布；未经核验不得宣称线上已生效。
- sub2api 曾在容器内自更新。迁移要保存**实际运行文件/镜像与摘要**，不能只按旧标签重建或重新添加过时程序覆盖挂载。

## 按需检索，控制上下文

- 本文件只留当前入口、长期规则和索引；不要追加大段发布流水、测试数量、快照摘要或已失效主机清单。
- 本次迁移详细回执：`/Users/zhuguoliang/.codex/operations/server-migration-20261203/report.md`；以后将新回执写在独立运维目录，只更新必要的当前状态。
- 精简前完整记录：[项目历史](.agents/history/project-before-20261203.md)、[运维历史](.agents/history/operations-before-20261203.md)。仅用 `rg` 按主题/日期定位后阅读小段；历史事实不能覆盖当前目标。
