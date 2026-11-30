# 香港到美国整站合并（2026-11-19）

## 已运行

美国SSH `aiproxy-us`，IP189.105.112.94、端口22。用户已将aiproxycode.com、api.aiproxycode.com、sub2api.aiproxycode.com、us.aiproxycode.com、www.aiproxycode.com解析到美国，公共DNS已复核。

New API位于/root/new-api，应用容器new-api、postgres、redis；sub2api位于/opt/sub2api，容器sub2api、sub2api-postgres、sub2api-redis。数据库文件分别/root/newapi-migration/newapi-pgdata与sub2api-pgdata；这是正式主库位置，不能按临时目录名称清理。主库分别PG15.17和PG18.3，仅Docker内网访问。两个应用systemd开机启动和容器自动重启已配置，不依赖香港隧道。

New API镜像revision8443acc516eb75ffe6f69d5b8539412f2a0e4ba6，镜像sha256:911621e87a079c93f8418dd7e25243b7962122a541eab723a145be3017475ee7。sub2api沿用源机实际运行二进制，SHA256为103fba846955f5cd0919c51b578e256ce5d4e691072b56a8a0b9102a975bcaf1；它与原镜像内文件不同，正式Compose只读挂载/opt/sub2api/runtime/sub2api，后续更新需处理这一挂载，不能只换镜像后声称程序升级。sub2api网络172.21.0.0/16；New API以172.18.0.1:8089访问本机sub2api。原香港桥接Nginx已撤下。

## 数据权威及切换

mustin1642全部用户关联数据以美国最后状态为准，其余账户、管理员1、渠道/价格/套餐配置以香港为准。最终1679用户、2598令牌；mustin保留5Key、124492日志，暂停基线quota348269152、used_quota1574121882、request_count123600。美国管理员旧数据完整留在受限备份和停止的旧实例，不计入现有香港管理员资金。

28类mustin表逐行校验；冲突主键映射（含日志、2个Key、1个赠送批次）同步到关联表，Key字符串不变，序列保留原高水位且只前进。所有53个public表中的其他香港行做计数和规范化行摘要核对。先隔离恢复/合并演练，生产两边停接新请求、在途结算完、等待批量写回，再正常退出。两源旧主库禁止写入、终止残留连接，复制重放到最后LSN后提升美国副本。原旧美国容器保留为*-before-consolidation，未删数据；香港旧写入容器停止并restart=no。

美国主站与us入口、sub2api健康、国内API入口均200，原管理员和mustin Key模型列表通过。香港仅暂时转发旧DNS访问至美国，使用TLS证书验证并保留客户端IP。美国WireGuard到香港关闭、临时迁移SSH隧道停止、复制专用角色/HBA和临时转移公钥撤销，版本跟随香港定时器关闭。反代中的香港IP仅作为过渡入口可信来源，不是美国取数目的地。

## 用户排除项目

Hub不再提供；独立Kuma监控、Telegram轮询机器人、手机代理不在美国启用。关闭Kuma站内展示选项。用户明确停止公共图库传输，未完成文件仅留私有staging，未宣称完整图库可用；现有用户作品及业务配置已最终同步。旧素材允许列表不变，下架敏感素材未重新公开。

## 自动部署与备份

GitHub仓库zhuguoliang1014/new-api的SSH_HOST=189.105.112.94、SSH_PORT=22、SSH_USER=root、DEPLOY_PATH=/root/new-api。原SSH_PRIVATE_KEY保持，公钥已安装美国。无需修改workflow YAML，它读取这些Secrets。实际重跑当前版本部署job135496942774：Actions44221602983 attempt2成功，于北京时间18:28:34落美国，版本/健康/HTTP验证通过。没有推送工作区改动。

自动发布仍先备份再拉固定digest、仅重建应用、失败仅回旧应用，保留当前账本。此次发布备份183716698字节，SHA256 24eeb0371334fe845a9eb1a317f26e1a518d0091daf14fcfc2cea12bab5e427f，全归档读取通过，回执/root/upgrade-recovery/newapi-auto-deploy/44221602983-2。

阿里云每日00:30拉取脚本来源已改美国22端口，保留原来源限制/强制导出公钥权限，SSH主机公钥通过已认证管理连接获取。首次独立两库备份/全读/SHA256成功：/var/backups/aiproxy-databases/2026-11-19-us-migration，总374961450字节，北京时间18:26:58完成。美国本地New API备份定时器继续运行。

## 香港退役前的域名尾项（已由下方域名收敛记录取代）

核心aiproxycode.com站点已独立。公共DNS仍为64.90.21.44的旧入口：92ai.asia、www.92ai.asia、sub2api.92ai.asia、sub2api-main.92ai.asia、aicloudroute.com、www.aicloudroute.com。若保留旧链接、客户端或旧OAuth回调，应全部改到189.105.112.94。92aiproxy.eu.cc、92aiproxy-api.eu.cc走Cloudflare代理，公网DNS不能证明其源站，用户需在DNS面板核对源站地址。旧入口DNS完成后再等缓存和旧连接消退，才能安全退订香港。

## 恢复边界

两机/root/upgrade-recovery/newapi-full-us-20261119保存基线/最终备份、受限配置、核验和映射；本机/Users/zhuguoliang/.codex/operations/newapi-full-us-20261119。不能将私钥、配置口令或数据库归档提交Git。美国开放后持续写入，是唯一权威；禁止直接恢复香港旧库、恢复美国旧独立库、启动旧应用造成双写。程序问题优先仅回应用；若必须迁回，需另行停写、从美国最新数据迁移。

## 美国实际渠道核验与最终收尾

香港WireGuard和临时SSH同步隧道关闭后，从美国New API实际进程网络执行最小文本请求，使用既有管理员Key、限定渠道且禁止跨渠道重试。六条启用的本站sub2api渠道均返回200并有生成结果：51/56/88（claude-sonnet-5-5），47/77（gpt-5.6-sol），130（gemini-3.5-flash-lite）。HTTP耗时约1.44–39.83秒；不能据此保证所有模型/所有上游账号或更大请求稳定。请求正常计费，无退款、无生图或重放未知结果。此前56号claude-haiku-4-5直接上游测试502，Sonnet及本站完整路径随后成功；Haiku异常保留，未擅自调整渠道或定价。其他停用渠道未启用。证据为受限恢复目录channel-connectivity-results.json及end-to-end-channel-results.json。

国内search的api.sousousouju6212.top上游已改189.105.112.94:443，保留Host/SNI与TLS验证，状态200。美国DNS缓存已刷新；主站/api/sub2api/us/www均解析美国。SSH同步和WireGuard停止后美国原Key/生成/数据库照常运行，现存香港到美国443/22连接是香港入口转发或管理连接，不能误称美国回源香港。

应用开机服务不再依赖wg-us；临时复制角色、HBA、Docker桥接55415/55418放行及迁移公钥已清理。仍保留的旧香港可信代理IP仅用于DNS过渡；旧域名未切换前不应切断其转发。正式数据库数据目录和旧账本恢复资料均保留。GitHub配置与异地备份已实跑通过，无需代码发布或额外部署脚本修改。

## 域名收敛最终结果（2026-11-19）

用户确认弃用aicloudroute.com、92aiproxy.eu.cc及相关旧入口；美港两侧9份旧站点/跳转配置移除或合并，保留共享upstream和WebSocket map。默认HTTP关闭连接、未知HTTPS拒绝握手，废弃域名不会落入默认主站。域名注册和外部DNS记录未删除，此处是服务器站点入口停用。

| 旧入口 | 最终目标 |
| --- | --- |
| 92ai.asia、www.92ai.asia | aiproxycode.com |
| sub2api.92ai.asia、sub2api-main.92ai.asia | sub2api.aiproxycode.com |
| api.92ai.asia | api.aiproxycode.com |
| us.92ai.asia | us.aiproxycode.com |

HTTP及HTTPS均308，保留request_uri中的路径和查询参数；除证书HTTP验证路径之外，所有业务路径（包括原API例外）统一跳转。旧API客户端应直接配置新域名，客户端是否自动跟随跨域跳转及保留认证头取决于客户端。92ai的证书新增api/us子域名，签发成功并加载；www继续单独证书。已验证现有六个旧入口公共DNS为189.105.112.94。未配置的任意新子域名仍需相应DNS和HTTPS证书，不能将上述结果解释为通配符证书已部署。

国内转发改以aiproxycode.com作TLS SNI，受限内部入口证书和应用Host对应更新。补齐Passkey允许来源https://aiproxycode.com及https://us.aiproxycode.com，保留原https://92ai.asia、旧RP ID及凭据；仅新增信任的网站来源，不移除已注册密钥。

12个HTTP/HTTPS定向请求及一次POST检查通过，URL路径/参数保留；五个废弃主机名HTTPS均拒绝。主站状态、sub2api健康、国内API状态200。未重启应用、未改用户/余额/订单、未发起新生成。配置快照、Nginx检查、证书签发日志和verification.json位于两机/root/upgrade-recovery/newapi-domain-consolidation-20261119。
