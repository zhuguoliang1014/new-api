# USDT 链上充值

New API 在「我的钱包 → 充值」与旧版钱包中提供 BNB Smart Chain 主网（BEP20）充值。用户输入 1–100 USDT，系统锁定应付额和站内额度，并为订单生成独立地址，30 分钟内由后台核实链上最终确认。过期订单不会自动恢复。单笔转账需要精确匹配应付额，拆分、错额、重复转账进入核对流程。首版仅接收 BSC 上 `0x55d398326f99059ff775485246999027b3197955` 合约的 USDT。

## 启用

| 环境变量 | 配置 |
| --- | --- |
| `CHAIN_USDT_ENABLED` | 设为 `true` 开放新订单，默认关闭 |
| `CHAIN_USDT_BSC_RPC_URL` | 受信任的 BSC 主网 HTTPS JSON-RPC，须支持 `eth_chainId`、`eth_getBlockByNumber("finalized")` 和带合约、收款地址过滤的 `eth_getLogs` |
| `CHAIN_USDT_BSC_XPUB` | 专用 EVM 钱包外部收款分支 `m/44'/60'/account'/0` 的标准 `xpub`。子地址按 `m/44'/60'/account'/0/<top_up_id>` 派生 |
| `CHAIN_USDT_COINGECKO_API_KEY` | 可选CoinGecko Demo API凭据；不设置时使用公共行情。USDT/CNY报价缓存一分钟，超过五分钟失效，不回退到固定1:1汇率 |

在隔离的钱包环境生成专用钱包并保存恢复材料，向 New API 提供外部分支扩展公钥。上线前用同一钱包路径核对一笔试单的地址，确认能控制该子地址并能从该地址签名转出 BSC USDT。New API 不接触私钥、助记词或扩展私钥。资金实际存放在各订单地址。由运营方在受保护的钱包环境手动归集，每个签出地址需要 BNB 支付 Gas。订单表保留派生索引 `top_up_id`、地址和扩展公钥的 SHA-256 标识，轮换钱包后仍要保留旧分支恢复材料和标识映射。

新订单开关还受现有支付合规设置控制。启用前检查主实例运行系统任务，确认 `chain_usdt_reconcile` 能在所用 RPC 上稳定完成扫描，并通过受控小额实付验证「地址 → 链上确认 → 余额 → 账单 → 归集」。每次改变生产环境配置或部署前遵循项目运维授权。停止新单时设置 `CHAIN_USDT_ENABLED=false` 并保留 RPC，既有订单继续对账。

## 接入 BEpusdt

在同机或受保护的服务网络单独运行 BEpusdt，固定已验证的版本。本地 API 联调覆盖 BEpusdt 上游提交 `8a91be6a155c28cc07db18aaad0ecd06aae71582`。后台启用 BSC RPC 和 USDT/USD 汇率同步；后者只用于BEpusdt原币订单登记，与站内动态折算报价分离。对接使用 `usdt.bep20`、USD 报价和经典精确匹配。USDT 金额精度至少为两位小数，最低可创建金额不高于 1 USD，最高可创建金额不低于 100 USD。BEpusdt 下单使用固定比率 `1` 传递原始应付 USDT，New API 使用CoinGecko USDT/CNY行情除以本站人民币充值单价（含充值分组倍率）折算站内额度。创建订单后固定到账额度；旧 `CHAIN_USDT_USD_PER_USDT` 不再参与计算。无需向 BEpusdt 预先添加地址或提供钱包密钥。

| 环境变量 | 配置 |
| --- | --- |
| `CHAIN_USDT_BEPUSDT_URL` | BEpusdt 服务根地址。HTTPS 或同机数字回环地址，如 `http://127.0.0.1:8080`。两个容器各有自己的回环地址，跨容器用 HTTPS 服务地址 |
| `CHAIN_USDT_BEPUSDT_TOKEN` | BEpusdt 的专用对接令牌，至少 32 个字符。通过受限环境文件注入 |
| `CHAIN_USDT_BEPUSDT_SITE_URL` | BEpusdt 可访问的 New API 站点根地址，如 `https://pay.example.com`。服务会向 `/api/chain-usdt/bepusdt/notify` 发送 POST |

三项都留空时使用直接扫链模式。配置任意一项时需同时提供其余两项。启用 BEpusdt 后，New API 根据站内订单号传入新派生的收款地址和准确应付额，确认网关返回的地址、金额、网络一致后显示二维码。注册失败时可从充值页重试，沿用仍有效的同一订单、金额和地址。该接入独立于现有易支付配置。

BEpusdt 的成功回调经签名校验后只把该订单的扫链时间提前。充值仍由 New API 的 BSC RPC 核对最终确认、USDT 合约、收款地址和实际金额，回调重复、先于链上最终确认或中途丢失时，由原有扫链任务完成对账。生产入口仅开放 BEpusdt 所需的访问范围，后台和服务端 API 采用受控入口。

验收时用两个测试账号分别创建同额订单，核对二维码地址与 BEpusdt 订单一致，付款后分别核对站内余额和充值账单。另需核对迟到付款、少付、重复回调，并验证子地址可签名转出。若需暂停开单，关闭 `CHAIN_USDT_ENABLED`，保留原 RPC 和 BEpusdt 配置供既有订单继续对账。

## 核对到账

- 后台系统任务只扫描最终确认块，使用链上交易哈希和日志索引去重。订单状态、余额、原始转账收据和扫描位置在同一事务提交。Redis 余额缓存沿用现有充值成功后的同步逻辑。
- 首版从创建起自动追踪地址 24 小时，扫描落后时先补到当时的链头再结束。支付后继续追踪：错额、重复付款和关单后付款在充值账单标记异常，日志含 `PAYMENT_REVIEW_REQUIRED`。24 小时以后的转款需要按原地址和交易哈希人工核实。
- `chain_usdt_receipts.amount` 保存链上精确金额，`disposition` 区分已入账和异常原因。管理员可在充值记录查看交易链接，并按订单号查全部收据。只有人民币实付走现有邀请返利，USDT 订单以 USDT 原币进入财务，收入汇总保留为待核对项。
- 订单地址不会重新发给其他用户。备份和恢复必须保全最新充值订单、地址和收据，避免回滚订单支付状态及地址分配记录。

```sql
SELECT t.trade_no, o.address, o.wallet_branch_id, o.pay_cents, o.bepusdt_trade_id,
       r.tx_hash, r.log_index, r.block_number, r.amount, r.disposition
FROM top_ups t
JOIN chain_usdt_orders o ON o.top_up_id = t.id
LEFT JOIN chain_usdt_receipts r ON r.top_up_id = t.id
WHERE t.trade_no = ?
ORDER BY r.block_number, r.log_index;
```
