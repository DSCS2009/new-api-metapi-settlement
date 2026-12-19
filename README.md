# New API × Metapi 按请求结算

让 New API 管理账号、密钥和额度，让 Metapi 选择上游。一次请求完成后，New API 使用这次请求对应的 Metapi 费用结算。直接使用同一把上游密钥产生的个人消费，不会通过余额变化分摊给其他用户。

本仓库是基于 [QuantumNous/new-api](https://github.com/QuantumNous/new-api) 的独立修改版，附带适用于 [Metapi](https://github.com/cita-777/metapi) 的 Node.js 扩展。两个服务运行在同一台 Linux 主机上，通过本地 Unix 套接字传递费用。没有额外的公网计费接口。

## 费用从哪里来

```text
客户端 ──▶ New API ──▶ Metapi ──▶ 实际选中的上游
             ▲            │
             └── 费用回传 ─┘
```

1. New API 根据本地模型价格检查余额并预扣额度，为每次发往指定 Metapi 地址的 HTTP POST 生成独立随机标识。
2. Metapi 核对专用下游密钥 ID，移除内部标识。路由成功后，扩展取出 Metapi 记录用量时的 estimatedCost 和路由编号。
3. New API 按标识接收费用，每个转发尝试最多接收一次。先汇总同一请求的有效费用，再换算为整数额度。原生结算流程处理差额和退款。

默认每单位费用对应 500,000 额度。例如，Metapi 记录 0.001920，结算扣除 960 额度。若已预扣 1,500 额度，New API 退回 540 额度。

| 用量日志标记 | 日志字段 settlement_source | 结算方式 |
| --- | --- | --- |
| Metapi | metapi | 采用该请求回传的正数费用合计 |
| 估价（费用为零） | fallback_zero | 回传合计为零，保留 New API 本地估价 |
| 估价（费用缺失） | fallback_missing | 缺少有效回传或等待超时，保留 New API 本地估价 |

**费用精度取决于 Metapi。** 上游可能没有提供完整用量，Metapi 也可能根据价格表估算。这里的成本与上游最终账单可能存在差异。请保留合理的本地价格，避免预扣过高或回退时费用过低。

## 兼容范围

| 组件 | 测试版本 |
| --- | --- |
| New API | [v1.0.0-rc.53](https://github.com/QuantumNous/new-api/tree/0143253591179419b6a1a374ee8e350018dd6c66) |
| Metapi | 1.4.0，使用 [Compose 示例](deploy/compose.yaml) 固定的镜像 |
| 构建工具 | Linux amd64、Go 1.27.5、Bun 1.4.4、Git、GNU tar |
| 运行环境 | 同一主机的 Docker Engine 和 Docker Compose v2，示例使用 SQLite |

- 适用于请求经过指定 Metapi 主机的 HTTP 转发。流式输出可能早于费用回传结束，带回传标识的响应最多等候 45 秒。迟到的费用不会触发二次扣款。
- 异步视频在提交时结算。图片、视频和部分原生协议可能触发估价回退。原生 WebSocket 和跨主机部署不在当前支持范围内。
- Metapi 扩展校验已测试的服务端文件摘要。升级或更换镜像后若摘要不匹配，扩展会记录提示并保留 New API 的原有估价。升级前请重新验证回传和结算。
- 费用按请求舍入。用量日志的 other 中记录 metapi_cost_micros，单位为百万分之一。管理员还可以查看 admin_info.metapi_receipts 和 metapi_local_quota。

## 从源码运行

以下示例适用于新的 Linux 环境，要求使用常规 rootful Docker，未启用用户命名空间重映射。已有实例请先备份数据，参照 [Compose 示例](deploy/compose.yaml) 合并所需配置。不要用新建的空数据目录替换已有实例。

### 1. 构建

在安装好指定版本的 Go 和 Bun 后执行以下命令。

```bash
git clone https://github.com/DSCS2009/new-api-metapi-settlement.git
cd new-api-metapi-settlement
bash scripts/build.sh
```

构建脚本从当前 Git 提交中导出干净的源码，执行测试，将程序和对应源码包写入 dist/。修改 new-api/ 后需要先提交改动。运行配置、密钥和数据库应保存在源码目录之外。

### 2. 初始化

```bash
sudo bash deploy/setup.sh
cd deploy
sudo docker compose config -q
sudo docker compose up -d
```

初始化脚本创建私有目录，并在首次运行时生成四个随机密钥，保存在 deploy/.env。请妥善保存和备份此文件。两个管理入口仅绑定本机地址。

- 打开 http://127.0.0.1:4000 ，使用 .env 中的 METAPI_ADMIN_TOKEN 登录 Metapi。配置上游后，专门为 New API 创建一个下游密钥，记下密钥值及其数字 ID。
- 用 sudoedit .env 将 METAPI_COST_KEY_ID 从 0 改为该数字 ID。这里填写编号，密钥值稍后填入 New API 渠道。执行 sudo docker compose up -d metapi 使设置生效。
- 打开 http://127.0.0.1:3000 ，完成 New API 初始化并建立管理员账号。仅在完成初始化和访问控制配置后再开放公网。

### 3. 配置渠道

在 New API 中添加渠道，基础地址填写 http://metapi:4000 ，密钥使用刚创建的 Metapi 下游密钥。保持主机和端口与 METAPI_COST_HOST 一致。

| 用途 | 渠道类型 | 配置 |
| --- | --- | --- |
| 通用模型 | New API | 导入上游模型，保留本地预扣价格 |
| 兼容 /v1/videos 的视频模型 | OpenAI | 单独分配视频模型，避免与通用渠道重复 |

启动日志应包含 Metapi 的 route cost callbacks active 和 New API 的 Metapi per-request settlement enabled。若只看到估价记录，请核对专用密钥编号、服务端版本、套接字目录权限和渠道地址。

## 测试与核对

```bash
cd new-api
CGO_ENABLED=0 go test -count=1 -run '^TestRouteCosts$' ./service
```

[结算测试](new-api/service/route_cost_test.go) 覆盖并发隔离、失败重试、重复费用、零费用及缺失费用。SQLite 用户可通过只读脚本核对指定渠道的消费和退款。以下编号仅为示例，请换成本机的 New API 渠道编号，在仓库根目录执行。

```bash
sudo python3 scripts/report.py --db deploy/data/new-api/new-api.db --channels 1 2
```

报表只统计数据库中保留的日志。如果修改过每单位额度，使用 --quota-per-unit 指定实际值。

## 源码与许可

- [New API 完整修改版](new-api/) 和 [变更说明](new-api/MODIFICATIONS.md)
- [结算与费用回传](new-api/service/route_cost.go) 以及 [Metapi 扩展](new-api/metapi-receipts.mjs)
- [构建脚本](scripts/build.sh) 和 [按用户汇总费用](scripts/report.py)

本项目遵循 [GNU AGPL v3](LICENSE)，并保留 [上游声明](NOTICE) 与 [第三方许可证](THIRD-PARTY-LICENSES.md)。前端保留上游链接和署名，页脚提供对应版本的完整源码下载。Metapi 本体由独立的上游镜像提供。
