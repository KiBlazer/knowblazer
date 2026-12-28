星桥支付回调处理器位于 services/payment/handlers/callback_handler.go。该文件负责回调验签和幂等处理。

支付服务通过共享处理器注册表加载该文件，因此迁移路径时需要同步更新注册表。
