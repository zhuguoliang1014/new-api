# sub2api 切换官方镜像（2026-11-21）

按用户要求，美国 `aiproxy-us` 上的 sub2api 已于北京时间 **2026-11-21 01:25:07** 重建为官方最新稳定版 **v0.2.24**，01:26:43 完成健康、配置及网络复核。

## 镜像与运行程序

- 官方项目：`Wei-Shaw/sub2api`；GitHub `releases/latest` 当次返回 v0.2.24，发布时间为北京时间 2026-11-20 17:19:50，非预发布。
- Compose 镜像：`ghcr.io/wei-shaw/sub2api:0.2.24@sha256:c1acdd4cd1c328e6df20e513944d72fff641d4ae8c07d207458156c97c74784a`。
- 镜像 revision：`5c2982a81b46e2142d0143d2f83c1ce9c4da1d24`。
- 实际运行进程、容器内程序与无网络临时容器中的官方程序 SHA-256 均为 `6cc1944eed3a387e8e7b3c83d33fe5b09100bcaada73cca658c6d0ab6eb8555a`。
- 正式配置仍为 `/opt/sub2api/docker-compose.yml`，项目名 `sub2api`，保留 `pull_policy: never`，部署前必须显式拉取目标镜像。

切换前镜像标签为 0.1.155，但被宿主机程序挂载覆盖，实际程序 `-version` 和公共接口均为 **0.2.23**，commit 为 `5af9afb588c4b014b3df9db7d4073af1f8ae01b6`。本次实际升级是 0.2.23 → 0.2.24，不能按旧镜像标签判断运行版本。

移除了 `/opt/sub2api/runtime/sub2api` → `/app/sub2api` 的只读覆盖挂载。现在应用仅挂载 `/opt/sub2api/data` → `/app/data`，直接执行官方镜像内的程序。旧宿主机程序保留在原处作为恢复材料，不参与当前运行。

## 备份与校验

受限恢复目录：`/root/upgrade-recovery/sub2api-official-image-20261121/`。

- 保存原 Compose、应用数据归档、官方发布及实际 commit 对比、前后容器检查和业务配置快照。
- PostgreSQL 全库备份 `database.before.dump` 为 **211,357,522 字节**，SHA-256 为 `e4cd4382eadbc2a9dc696448f4d0cac41f42169fbd812f4b10e3f479c0df7207`。
- 归档全量读取通过，并完整恢复到独立校验库 `sub2api_verify_20261121`；106 张 public 表全部恢复，随后已删除校验库。
- 恢复后核对：1 用户、1051 上游账号、21 分组、17 Key、688572 用量日志、289 设置、298 账号分组关联，与备份基线一致。
- 从实际旧 commit 到目标版本没有 migration 文件变化；运行后数据库列结构、`schema_migrations` 和 `atlas_schema_revisions` 与升级前完全一致。

生产库未进行恢复或覆盖，正常生产写入保留。

## 上线核验

- 容器 `healthy`，重启次数 0；实际版本 0.2.24。
- 17 把原 Key、17 个分组的 `/v1/models` 均返回 200，模型清单与升级前相同。
- 本机和正式域名健康、公共配置、首页与 JS/CSS，加主站及美国入口状态，共 13 项 HTTP/资源检查通过。
- 从正在运行的 New API 容器，经原 `172.18.0.1:8089` 地址验证 Anthropic、OpenAI、Gemini 三类 Key 的模型列表，均返回 200。
- 用户身份及鉴权配置、分组全字段、Key 配置、settings、数据库结构与迁移账本快照均一致。
- 应用环境变量按键值比较一致，端口、额外 hosts、重启策略及数据目录保持一致。核验脚本起初将环境变量列表顺序差异误判为变化，改为键值比较后确认无值变化，应用未因此再次重建。
- 其他原有 14 个容器对象的 ID、启动时间、镜像均一致；PostgreSQL、Redis、New API 均未重启。
- 本次升级验收未发送公告、未发起付费生成；模型列表检查不能替代上游生成及计费全链路验收。同时间其他独立运维操作以其专门记录为准。

## 应用恢复

目录内 `rollback-app-only.py` 带当前 Compose、运行镜像、迁移账本及旧程序哈希守卫。仅在明确需要回退并核对当前状态后，执行 `python3 /root/upgrade-recovery/sub2api-official-image-20261121/rollback-app-only.py`，恢复原镜像及旧程序挂载，再核验健康与入口。

该脚本通过语法校验，未执行实际回退，不恢复或覆盖数据库。若后续应用、Compose 或迁移已变化，必须重新评估兼容性。

以后升级继续使用官方镜像，先备份、拉取并核验目标版本，再更新完整版本和 digest、仅重建 sub2api。不要重新加回旧程序覆盖挂载，也不要只改 tag 而保留旧 digest。
