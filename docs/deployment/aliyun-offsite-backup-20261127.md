# New API / sub2api 阿里云异地备份

初次部署于 2026-11-27。调度于 2026-11-29 简化。生产来源为 `ssh aiproxy-us`，备份接收端为 `ssh aliyun`。本说明不保存数据库口令、SSH 私钥、机器人 token 或加密仓库密码。

## 运行方式

阿里云主动拉取美国生产数据库，任务在服务器上执行，不依赖本机 Codex 开着。

| 任务 | 北京时间 | 保存位置 / 状态 |
| --- | --- | --- |
| 两库及恢复配置备份 | 每小时 05 分，失败后间隔 10 分钟补跑一次 | `/var/backups/aiproxy-restic` 加密仓库 |
| 仓库全数据读取及两库隔离恢复 | 每周日 03:35 | `/var/lib/aiproxy-backup/last-restore.json` |
| 新鲜度、容量、定时器及恢复状态检测 | 每 15 分钟 | systemd health 服务与本机状态文件 |

小时仓库按同一备份组保留 24 份小时、14 份日、8 份周、6 份月恢复点，重合恢复点共享存储；长期历史需随时间积累。每小时备份完成后校验仓库结构，每日整理已不受保留策略引用的数据。每日恢复点由小时仓库保留。原每日 00:30 的独立导出已停用，既有归档仍在 `/var/backups/aiproxy-databases`。

## 备份范围

- New API 的 `new-api` PostgreSQL 全库，包括用户、Key、额度、订单、订阅、渠道、价格配置及当前同库消费日志。
- sub2api 的 `sub2api` PostgreSQL 全库，包括用户、上游账号、分组、Key、设置及用量数据。
- 两个 Compose 文件及 `.env`、实际运行容器环境与镜像元数据、数据库角色定义；这些包含恢复解密账号凭据所需的配置。
- New API `/root/new-api/data`；sub2api 当前配置、模型价格与插件；Nginx 配置及证书材料。
- 不把运行中的 PostgreSQL 数据目录当作逻辑备份，不备份 Redis 缓存，不把旧 sub2api 程序覆盖挂载重新带入当前部署。

生产端仅增加受限制的导出命令，仍限制来源为阿里云 IP，保留强制命令及禁止转发等 SSH 限制。阿里云持有拉取私钥；生产端没有能够删除阿里云备份的反向登录私钥。

导出使用一致性逻辑归档；两套库各自取得独立快照，并非跨服务的同一事务。传输另行压缩，归档进入仓库前完整读取并计算 SHA256。只有两库和恢复配置都成功，才生成一次完整快照。先前成功恢复点不会被失败导出替代。

暂存目录仅 root 可读。容量守卫按上一轮归档体积预留空间，并限制导出文件大小，保留至少 2 GiB 余量；容量不足时保留旧恢复点并报错，不通过清空历史强行腾空间。中断遗留的本任务暂存文件会在取得互斥锁后的下次执行中清理。健康检查区分暂存占用和持久仓库占用，避免正常备份或恢复演练触发容量误报。仓库密码另存阿里云 `/etc/aiproxy-database-backup/restic-password`；本机受限恢复目录也保存了一份，不在 Git 中。

## 日常检查

```bash
ssh aliyun '/usr/local/sbin/aiproxy-offsite-backup --health'
ssh aliyun 'systemctl list-timers --all --no-pager | grep aiproxy-offsite'
ssh aliyun 'journalctl -u aiproxy-offsite-backup.service -n 30 --no-pager'
ssh aliyun 'journalctl -u aiproxy-offsite-health.service -n 20 --no-pager'
```

`--health` 退出码为 0 才表示检查通过；它检查最近一次成功备份是否未超过 90 分钟、下一轮暂存容量，以及最近恢复验证的时效。输出也保留最后一次尝试是否失败，供诊断。通知检测另检查两个定时器和最近隔离恢复服务是否失败。

需要立即补一轮时：

```bash
ssh aliyun 'systemctl start --no-block aiproxy-offsite-backup.service'
```

小时导出与隔离恢复共用阿里云上的锁。恢复验证在锁占用时等待。小时导出遇到锁占用或其他失败，等待 10 分钟后补跑一次，期间不持锁。同一服务仍在运行时，定时器会跳过这次触发。

## 查看与取回恢复点

在阿里云 root 会话中设置：

```bash
export RESTIC_REPOSITORY=/var/backups/aiproxy-restic
export RESTIC_PASSWORD_FILE=/etc/aiproxy-database-backup/restic-password
export RESTIC_CACHE_DIR=/var/cache/aiproxy-restic
restic snapshots --tag aiproxy-complete
```

每个快照中的固定文件路径为：

```text
/var/lib/aiproxy-backup/current/new-api.dump
/var/lib/aiproxy-backup/current/sub2api.dump
/var/lib/aiproxy-backup/current/recovery.tar
/var/lib/aiproxy-backup/current/manifest.json
/var/lib/aiproxy-backup/current/SHA256SUMS
```

取出指定快照的单个文件可用 `restic dump 快照ID 完整文件路径`。用重定向将其保存到权限 600 的文件，或直接流向替代服务器的恢复进程；先确认目标剩余容量。配置包包含敏感凭据，仅在受限目录中查看、解包。

真正迁移时，先在替代服务器恢复空数据库、原始角色与应用配置，使用相同 PostgreSQL 主版本；核对镜像、数据、解密配置和应用健康后再切入口。原美国服务器如果仍可访问，需要先明确停写并处理在途结算。不能直接覆盖正在写入的生产库，也不能启用旧香港账本形成双写。

每周自动验证会从阿里云仓库读回归档并核对 SHA256，在无外网、无公开端口的临时 PostgreSQL 容器中实际恢复两库，统计全部业务表并检查关键表非空，随后删除验证库及其临时卷。它验证备份可恢复，不会启动业务应用或调用上游模型。

如果验证进程因断电或强制结束中断，后续任务会在持有互斥锁时检查遗留容器。只有名称、用途标签、无网络模式和匿名卷均符合本任务的临时验证容器才会被清理；普通容器、宿主机绑定目录和具名卷会被拒绝处理。

## 配置与限定恢复材料

- 阿里云本次调度回退目录为 `/root/backup-recovery/offsite-simplify-20261129-6s28GT7y/`。`bash configure.sh rollback` 仅还原本次更改的脚本、服务与每日 cron 配置。
- 阿里云初次部署材料为 `/root/backup-recovery/aliyun-db-backup-20261127/`。
- 美国：`/root/backup-recovery/aliyun-db-backup-20261127/`。
- 本机：`/Users/zhuguoliang/.codex/operations/aliyun-db-backup-20261127/`。

初次部署目录保存脚本、原配置、安装摘要与验证回执。调度回退保留归档、仓库和生产数据库。

## 首次核验与通知

告警发送到用户指定的 163 邮箱，完整地址保存在阿里云受限 `mail.json` 中。阿里云使用独立保存的现有 SMTP 凭据通过 TLS 发送，发送不依赖美国生产服务器仍然在线。每 15 分钟检测。超过 90 分钟未取得完整快照、容量不足或恢复验证异常时告警。一次持续异常期间发一封，所有异常恢复后发一封。邮件凭据只保存在受限配置，不提交 Git。

后续轮换站点 SMTP 凭据时，也要更新阿里云 `mail.json` 并重新执行一次 `aiproxy-offsite-notify --test`。

2026-11-27北京时间14:58:16首轮快照`ae0fba83`成功；15:11:17完成New API78表、sub2api112表实际恢复及全部关键表检查，归档SHA256和仓库51包全读通过。验证容器与匿名卷已删除。首轮仓库约408MiB，清理后阿里云余约9.5GiB，三个定时器与健康检查通过。

详细回执保存在本机受限目录 `report.md` 和服务器状态文件。测试邮件已被SMTP接受；这只代表发送端交付成功，不等于已确认用户收件箱或阅读状态。当前已验证数据库恢复，未验证整套业务应用故障切换。
