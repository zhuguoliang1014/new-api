# New API 到本机 Sub2 改为内网直连

北京时间2026-11-21 01:25:28执行，01:26:31核验完成。用户授权将New API连接本机Sub2的渠道改为内网直连。

## 修改范围

仅渠道132「Sub / 企业特供」的base_url从`https://sub2api.aiproxycode.com`改为`http://172.18.0.1:8089`。该地址是美国宿主Docker桥接地址，映射到Sub2容器8080端口；不是New API容器内的127.0.0.1。

渠道36、51、56、67、69、77、86、88、116、130此前已使用该内网地址，未重复修改。停用状态均保留；65是其他上游，未修改。现有132的Chat→Responses策略保持，其他options、abilities与渠道配置前后一致，正常消费产生的计数变化保留。

## 核验

从New API网络命名空间访问公网HTTPS和内网HTTP的健康接口均200；同一渠道Key的模型接口均200，9个模型名单完全相同，覆盖渠道现有7模型。测试工具的域名解析使用已核对的当前IP显式resolve，未改应用DNS。

等待实际渠道缓存刷新后，用既有管理员Key限定132且单次选路，分别发起最小Chat和Responses流式请求，均HTTP200、正文OK、usage与协议终止完整。New API日志2098290/2098291，转换链分别OpenAI Compatible→OpenAI Responses和OpenAI Responses；两笔共1132quota=0.002264站内额度。仅为接口连通验证，不将两次独立生成时间用作模型提速证明。

New API/Sub2健康，六个容器镜像与启动时间前后一致；未重启、修改业务代码、提交push或发布应用。变化仅为132的base_url。

## 备份与回退

服务器材料`/root/upgrade-recovery/newapi-sub2-internal-20261121`，受限保存变更前渠道/options/abilities快照、apply.sql、rollback.sql及核验；本机摘要和脚本位于`/Users/zhuguoliang/.codex/operations/newapi-sub2-internal-20261121`。

全库归档186439040字节，SHA256 `884fe43c3835554760cea7d520ddb7566ad754bbdf5d063508d93fca0c271cd4`，pg_restore完整读取通过。变更事务ROLLBACK演练成功，原值与关键渠道字段守卫防止覆盖并发修改。逆向SQL仅恢复132的base_url，实际回退未执行；不能因地址调整恢复整库或覆盖业务账本。
