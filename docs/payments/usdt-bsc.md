# USDT 余额充值

## 付款与到账

钱包的在线充值页提供 USDT 支付。新订单仅支持 BSC（BEP20）、Ethereum（ERC20）、Polygon PoS、Arbitrum One。订阅购买不提供 U 支付。USDC、TRON 以及旧订阅订单保留原始记录和查账能力。

用户输入人民币本金，最低 1 元，最多两位小数。网关接口最多接受六位整数。快捷金额为 10、20、50、100、200、500、1000 元。每 1 元对应 1 美元站内余额，额外赠送本金的 1.5%，赠送额四舍五入到美分后再相加。充值 25 元到账 25.38 美元，充值 100 元到账 101.50 美元。USDT 不叠加其他支付方式的折扣、分组倍率或手续费，支付宝原规则不变。

`POST /api/user/chain-payment/quote` 和 `POST /api/user/chain-payment` 使用 `amount_cny` 十进制字符串、`network` 和 `asset=USDT`。旧钱包的 `credit_amount` 仍按等值本金接受。不能同时传两个金额，不能直接提交原币数量 `amount` 或订阅套餐。报价只读。创建订单时按用户串行检查余额上限和待付款数量，同一网络、商户地址、用户和本金重试沿用原订单。每人最多 3 笔有效 U 支付待付款订单，每笔 30 分钟。

以 CoinGecko 的 USDT/CNY 报价将人民币本金换算成 USDT。报价缓存一分钟，刷新失败时仅可沿用五分钟内的行情。向 BEpusdt 发送人民币本金、实时汇率和网络，最终转账数量由网关分配。金额允许在换算值减 0.001 至加 0.101 USDT 的范围内调整，最多六位小数。匹配调整不改变余额。充值页直接选择网络，仅展示人民币本金、赠送和到账余额，保留两位小数。确认时核对本地订单号、网关单号、网络、币种、本金、收款地址和有效期，再使用配置的网关根地址与已验证的网关单号打开收银台。请按收银台显示的精确金额转账。

## 配置

| 变量 | 用途 |
| --- | --- |
| `CHAIN_USDT_ENABLED` | 新订单开关，关闭后继续核验原订单 |
| `CHAIN_USDT_EVM_ADDRESS` | 四条 EVM 网络共用的已核对商户收款地址 |
| `CHAIN_USDT_BSC_RPC_URL` | BSC 主网 HTTPS RPC，链 ID 56 |
| `CHAIN_USDT_ETH_RPC_URL` | Ethereum 主网 HTTPS RPC，链 ID 1 |
| `CHAIN_USDT_POLYGON_RPC_URL` | Polygon PoS 主网 HTTPS RPC，链 ID 137 |
| `CHAIN_USDT_ARBITRUM_RPC_URL` | Arbitrum One 主网 HTTPS RPC，链 ID 42161 |
| `CHAIN_USDT_BEPUSDT_URL` | BEpusdt 的 HTTPS 根地址，必须同时支持创建、查询和取消订单 |
| `CHAIN_USDT_BEPUSDT_TOKEN` | 专用网关令牌，仅存受限环境文件 |
| `CHAIN_USDT_BEPUSDT_SITE_URL` | 可接收回调的 New API 站点根地址 |
| `CHAIN_USDT_COINGECKO_API_KEY` | 可选的 CoinGecko Demo API 凭据 |

发布前先确认网关根地址允许 New API 访问 `/api/v1/order/create-transaction`、`/api/v1/pay/info` 和 `/api/v1/order/cancel-transaction`，并核对网关启用的币种、网络、收款地址和金额上下限。旧的 `/_payments/bepusdt` 入口只代理创建，继续使用该入口会关闭新订单。RPC 必须支持 `finalized`、按交易哈希获取收据和按高度读取区块。只显示配置可用的网络。开单和入账时服务端自动核验主网和最终确认区块。

历史 TRON 订单查账沿用 `CHAIN_USDT_TRON_ADDRESS`、`CHAIN_USDT_TRON_RPC_URL`、`CHAIN_USDT_TRON_API_KEY`。保留旧网络的 RPC 直至原订单完成核对。新订单不需要钱包私钥、助记词或派生公钥。

## 查账与结算

`chain_usdt_orders.fiat_cents` 记录人民币本金分，`bonus_cents` 记录赠送美分，`quota` 锁定含赠送的总额度。`pay_amount` 保存网关返回的 USDT 精确数量。`top_ups.money` 记录实际支付的 USDT，财务仍按原币统计，不将赠送额算作现金收入或人民币推广返利基数。

签名通知只触发提前查账。主动查单逐项核对网关记录与原订单，付款成功后使用交易哈希核验链 ID、最终确认高度、成功收据、规范区块、USDT 合约、收款地址和精确数量。收据必须恰有一条匹配转账。区块时间不得早于创建时间，且必须严格早于截止时间。收据、按网络和交易哈希的唯一认领、钱包余额和订单状态在同一事务中写入。

取消前先查单。待付款订单须收到网关取消回执，确认中的转账不能取消，已付款订单只能经过链上核验后入账。过期后隐藏收款信息，网关暂时不可用或仍在确认时最多延迟一小时核对，付款期限不顺延。异常付款留待人工核对，不自动退款。

旧记录的新增金额字段默认为零，按原报价、原网络、原币种和原权益结算，不追赠。旧派生地址继续使用原跟踪策略。旧共享地址按原订单和保护期对账，跳过已绑定新订单的转账，防止两条路径重复入账。上线回退须先停止新开单，保留新订单查账能力和最新账本，不回滚用户余额或整库。
