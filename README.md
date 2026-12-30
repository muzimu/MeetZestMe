# 碰个面 · MeetZestMe

面向多人聚会的选址与出行决策应用。每个人从自己的常用地点出发，系统通过高德地图计算所有参与者的到达时间，并按最远成员用时、平均用时、总体方差或评分排序候选地点；平台 AI 基于真实候选与路线进行流式推荐，也支持用户自带 API Key 在浏览器本地直连模型。

## 功能

- 邮箱注册与验证码登录合并为「邮箱注册/登录」；无密码账号首次登录后会提示设置密码，平台管理员可创建无邮箱的用户名 / 密码账号。
- 平台管理员 `muzimu` 可查看所有用户和组织，调整每个用户与模型的每日额度，管理开放模型与五套预设提示词。
- 用户最多保存 5 个常用地点并设置标签（家、公司、地铁站等）及每个地点的默认交通方式；未选择时默认公交地铁且地铁优先。在活动里选择自己的出发位置时，可直接点选自己保存的常用地点；保存本次位置后可以选择是否把它设为默认位置；在设置页设置默认位置时，会自动填入此前尚未设置位置的活动中，已有位置的活动不会被覆盖。个人隐私设置可控制默认位置的可见范围：默认仅活动内可见，也可选择组织内可见或公开；另可单独设置默认位置是否对好友可见，默认开启，关闭后好友页不返回也不展示默认地址与交通方式（若同时选择公开，好友仍可在公开出发地列表看到）。其他常用地点始终仅自己可见。组织邀请模式默认为无需确认直接加入，也可设置为需要本人手动通过。
- 好友支持按完整用户名精准搜索后添加；好友申请策略默认需要本人确认，也可设为直接成为好友。双方成为好友且对方允许展示时，可在「好友」页看到彼此的默认出发地与交通方式，并可删除好友。其他用户只能通过完整用户名找到目标，模糊用户名不会匹配。
- 用户可创建或申请加入组织；组织创建者不限数量地任命组织管理员；组织管理员可按用户名关键字模糊搜索并邀请用户、审核加入申请、移除普通成员、生成邀请链接并修改组织名。对方开启邀请确认后，邀请会进入待确认列表，用户可接受或婉拒，管理员也可撤回；新用户通过邀请链接注册后自动入组。
- 发起人可在创建时取消勾选「我（发起人）」，只为实际参加的人计算路线和用时。发起人仍能管理活动和设置当前方案。取消勾选时默认允许所有参与者设置当前方案，发起人可以手动关闭。组织活动的本次位置、选址与讨论对发起人、参与者和平台管理员可见。
- 发起活动时可在「所属组织」选择「我的好友」。只选 1 位好友时，活动独立于组织，仅发起人和这位好友可查看内部详情与选址，且不能追加第三人。选择 2 位及以上好友时，系统会用发起人和所选好友的用户名自动创建组织，发起人成为组织管理员。
- 活动默认是「未公开活动」，发起人可在创建时或活动页的「公开设置」中改为「公开活动」。公开活动会展示在游客与登录用户首页，所有人无需登录即可查看活动时间、地点、详情及组织者填写的联系方式；游客可通过电话、邮件或复制联系方式联系组织者确认参加。公开页不返回参与人名单、出发位置、路线、AI 方案或内部讨论，普通用户也不会因活动公开而获得 `/api/event/{id}` 的内部访问权限。
- 多人路线规划不设固定人数上限（实际耗时随参与者与候选数量增加），提供最远优先、平均最快、用时最接近、口碑优先四种排序，缺路线地点始终排在完整地点之后。开启「考虑交通公平」后会沿参与人的真实交通路线生成多个搜索锚点，扩大候选池后再用每个人的实际路线比较。高德按原始关键词找到的地点不足时，系统会用候选的品类继续补搜并与原结果去重合并，避免具体店名只能返回一家店。每次新的选址（AI 对话或手动搜索）都会保存为一个方案，可在结果面板切换查看不同品类，最多保留 12 个方案。参与人、出发位置或交通方式变化后，活动会保留方案和对应讨论，并将出行信息不匹配的方案标为「已过期」。恢复到生成方案时的出行信息后，过期标记会自动消失。
- 平台 AI 默认每人每天共享 3 次免费对话，可按模型单独设置上限；北京时间每日零点重置，失败请求自动退还额度。
- 平台管理员可在「平台管理 → 使用记录」查看每次成功使用平台 AI 的时间、用户、模型，以及扣减后的当日剩余额度；记录按北京时间展示。
- 用户可填写自己的 OpenAI 兼容 API 地址、Key 与模型，请求由浏览器直接发往模型服务，Key 仅保存在浏览器 `localStorage`，不消耗平台额度。
- 为本地模型提供带登录令牌鉴权的 HTTP MCP 工具：`find_venues` 与 `current_venues`。
- 完整移动端适配；预设与重新生成的头像均为浅肤色 DiceBear Adventurer 卡通 SVG。
- 支持在「我的」中重新生成头像：浏览器使用随机 seed 驱动与预设相同的 DiceBear Adventurer 引擎本地渲染 SVG，并固定浅肤色与预设配色；每次生成 6 个方案并替换上一组，点击选择并确认后才更新个人资料。不调用平台或个人 AI，不消耗任何 AI 额度。

## 技术栈

- 前端：TypeScript、React 19、Vite 8、Lucide、原生 CSS
- 后端：Go 标准库 HTTP 服务、GORM、SQLite / PostgreSQL
- 地图：高德地图 JS API v2（后端代理）+ Web 服务 API（地点搜索、路线规划）
- AI：平台通过 [CloudWeGo Eino](https://github.com/cloudwego/eino) 编排意图解析、选址和流式回答，默认支持 Magpie 和 OpenAI 兼容接口。接入其他协议时，可在 [settings.chatModels](internal/app/ai.go) 中提供 Eino 的 `model.BaseChatModel` 实现。若服务拒绝 JSON 模式参数，适配器应返回或包装 `errors.ErrUnsupported`，触发一次普通模式重试。
- 部署：Docker 多阶段构建，Caddy 反向代理

## 本地运行

需要 Go 1.27.5+、Node 22+。

```bash
cp deploy/config.example.yaml deploy/config.yaml
# 编辑 config.yaml，填入 admin_password、SMTP、高德两个 Key、Magpie URL 与 Key

cd web && npm ci && npm run build && cd ..
go run .
```

访问 <http://localhost:8080>。

也可以直接用 Docker：

```bash
docker compose -f deploy/docker-compose.yml up -d --build
```

## 配置说明

完整示例见 [`config.example.yaml`](./deploy/config.example.yaml)。`config.yaml`、`.env*` 和数据库文件均在 `.gitignore` 中，不会进入 Git。

- `admin_password`：首次初始化数据库时创建平台管理员 `muzimu` 的密码，不会在之后每次启动时覆盖已有密码。
- `database.driver`：`sqlite` 或 `postgres`。生产建议使用 PostgreSQL，例如：
  `host=db user=meetzestme password=... dbname=meetzestme port=5432 sslmode=disable TimeZone=Asia/Shanghai`
- `email`：SMTP 配置。163 邮箱 465 端口使用 `tls_mode: ssl`；若使用 587 端口改为 `starttls`。部分邮箱需要填写客户端授权码。
- `amap.web`：高德 Web 服务 Key，后端调用地点搜索、逆地理编码与路线 API。
- `amap.js` / `amap.security`：高德 JS API Key 与安全密钥，只由后端代理使用，不直接暴露给浏览器。
- `ai`：初始平台模型网关配置。部署后可以在管理后台同步模型列表、勾选对普通用户开放的模型并修改 Key。

修改 `config.yaml` 后需重启服务。

## 候选与数据来源

- **搜索区域**：默认以所有参与人出发地的地理中心为起点；开启「考虑交通公平」时：
  - 两人同为公交：分别计算 A→B 与 B→A 双向公交路线，各自从路线中点附近排名途经站点（上车站、下车站、途经站，地铁优先），双向轮流取最多 6 个候选站；随后分别调用高德计算两人到每个候选站的真实公交用时，按 `两人平均用时 + 两人用时差` 最小选站。次优站、两方向路线中点与 25%/75% 沿途点作为补充锚点；无法获取站点或两人路线时，回退到折线中点或最近站点。
  - 两人同为驾车：若路线折线中点落在高速、高架、快速路、立交、匝道、隧道或收费站（道路名含“辅路”除外），主搜索点移到离中点最近的地面道路出入口位置，原中点与 25%/75% 沿途点仍作为补充。缺少道路信息时保留中点，由半径扩展和真实路线用时兜底。
  - 两人为其他相同交通方式：以路线中点为主搜索点，并补充 25%/75% 沿途点。
  - 两人交通方式不同：不平均两种路线坐标，而是分别生成各自真实行程路线并从两条走廊取样；遇到公交路线时补充靠近中心的站点锚点。
  - 多人：分别生成每个人到初步集合点的真实路线，再叠加耗时加权中心、地理中心和沿线取样点；公交路线补充靠近中心的站点锚点。锚点间隔至少 1.5 公里、最多 6 个额外锚点，只用于发现候选，不直接代表最终答案；所有候选仍计算全员真实路线再排序。
- **候选地点**：调用高德地图 Web 服务的地点周边搜索（`/v5/place/around`），按关键词、排序权重和 2.5→10→40→50 公里逐级扩大半径。路线锚点再各补充周边候选；合并主搜索点与各路线区域时使用**分区配额 + 轮流补充**，每轮从每个区域各取一个合格且未重复的地点，避免靠前的搜索点占满候选池。首轮保证每个有结果的区域至少一个代表，之后按轮补满最多 25 个参与实际路线计算的候选池；最后一轮名额不足时按评分和地点标识稳定裁剪。最终只返回用户设置的数量（最多 20 个）。原始关键词不足时，会从高德返回的 `business.keytag`、`business.rectag` 和 POI `type` 提取品类继续补搜。
- **路线与用时**：逐位参与人调用高德路线规划，公交地铁使用 `/v5/direction/transit/integrated`，驾车、步行、骑行使用对应 `/v5/direction/{mode}`；平均用时是全员分钟的平均值，最远成员取每个人用时中的最大值，方差是总体方差。
- **评分**：直接读取高德地点结果中的 `business.rating`，不是平台自建评分，也不汇总用户评价。用户设置最低评分后，服务端会在计算路线前做硬过滤，高德未返回评分或评分为 0 的地点视为无法确认达标，不进入候选。评分与分钟不再相加成一个综合分：最远优先依次比较最远用时、平均用时、评分和方差，平均最快只看平均用时，用时最接近看方差，口碑优先先看评分；价格不参与排序。
- **人均消费**：直接读取高德地点结果中的 `business.cost`（元/人），属于高德商家资料，可能缺失、为 0 或与到店实际价格不一致；界面仅在大于 0 时展示。用户设置最低/最高人均后，服务端会在计算路线前做硬过滤；设置预算时，高德未返回价格或返回 0 的地点无法确认是否符合预算，因此不会进入候选。
- **需求提取与筛选优先级**：预算、评分、关键词、排序等自然语言需求由模型以 `response_format: json_object` 提取为结构化 JSON，不再用中文正则解析；服务端严格校验字段类型、取值范围和未知字段，并执行最终硬过滤。“低于/高于”使用严格边界，其余区间含边界。合并优先级为**本轮明确要求 → 手动设置 → 已有筛选 → AI 推断**；模型应省略未提及字段，只有明确取消时才清空，不能返回 0 覆盖手动设置。筛选或关键词发生变化时禁止直接读取旧候选，必须重新搜索。
- **大众点评评分**：美团/点评开放平台的商户数据接口需要企业服务商权限和商家授权，普通高德 Web Key 不能直接调用，也不应通过抓取网页获取；在获得正式接口授权前，平台继续使用明确标注来源的高德评分，不伪造点评分。
- **AI 的职责**：平台 AI 只负责把需求提取为结构化条件，并根据上述真实候选、评分、价格与路线写推荐理由，不生成或改写这些数值。

## 角色与权限

| 角色 | 权限 |
| --- | --- |
| 平台管理员 `muzimu` | 查看全部用户、组织和组织活动及用户地点；可移除任意组织内的活跃成员（含组织创建者与组织管理员）；查看平台 AI 使用记录；创建无邮箱账号；调整任意用户资料、地点和额度；管理模型与预设提示词；不能访问自己未参与的无组织双人好友活动的内部详情与选址 |
| 组织创建者 | 自动成为组织管理员；可任命或取消其他组织管理员；可邀请成员、审核申请并移除除自己外的组织成员（含其他组织管理员） |
| 组织管理员 | 按用户名模糊搜索并邀请新成员、审核或拒绝加入申请、撤回待确认邀请、移除普通成员、修改组织名；不能移除组织创建者、其他组织管理员或自己，不能任命其他管理员 |
| 普通成员 | 查看按隐私范围向自己公开的成员默认位置、参加活动和与 AI 交互；可修改自己的资料、默认位置隐私范围、默认位置对好友可见性、组织邀请模式、好友申请策略及活动中的本人本次出发位置；活动发起人可设置或取消活动公开 |
| 游客 | 无需登录浏览公开活动列表与详情、复制或通过电话/邮件联系组织者；不能访问组织、内部活动、参与者位置或 AI 选址 |

## 自带 API Key 与本地模型

在「我的 → AI 模型与额度」中填写 API 地址（如 `https://api.example.com/v1`）、Key 和模型名后，浏览器会直接调用该服务的 `/chat/completions`。

- 服务必须允许当前站点的跨域请求（CORS）。浏览器直接请求第三方服务且不上传 Key 时，CORS 是浏览器的强制限制。
- 浏览器先以 JSON 模式让个人模型提取结构化需求并严格校验，再按合并后的条件调用本地 MCP 工具，最后由模型流式总结；若网关不支持 `response_format`，会自动去掉该字段重试一次。调整筛选条件时不会直接调用 `current_venues` 回读未经筛选的旧候选。
- 本地模式的模型请求不经过本平台服务器，个人 Key 不会出现在任何发往本平台的请求中，也不消耗平台额度。
- 本地模型完成回答后，浏览器自动将提问、回答和模型名同步到对应方案，沿用活动内部讨论的可见范围。同步失败时可在回答下方重试。

### HTTP MCP

地址：`POST /mcp/{eventId}`，要求请求头 `Authorization: Bearer <登录令牌>`，且登录用户必须是该活动参与者（平台管理员可访问组织活动，但不能访问自己未参与的无组织双人好友活动）。

工具：

- `find_venues`：按活动参与者本次出发地搜索关键词地点，调用高德计算路线，返回全员平均分钟、总体方差、评分与各人路线摘要。`sort` 支持 `mean`、`variance`、`balanced`、`rating`；`minRating`、`minCost`、`maxCost` 为硬过滤，另有对应的 `*Exclusive` 严格边界字段。
- `current_venues`：读取活动当前方案（最近生成或切换的方案）的候选与路线。

该接口支持 MCP Streamable HTTP（`initialize`、`tools/list`、`tools/call`），调用 MCP 不消耗平台 AI 对话额度。

## SSE 与 Caddy

平台 AI 对话通过 `POST /api/event/{id}/chat` 以 SSE 返回。生产 Caddy 反向代理必须关闭响应缓冲，模板见 [`deploy/meetzestme.caddy`](./deploy/meetzestme.caddy)：

```caddyfile
meet.muzimu.cn {
	tls {
		issuer acme {
			dir https://acme.zerossl.com/v2/DV90
		}
	}
	reverse_proxy meetzestme-app:8080 {
		flush_interval -1
		header_up X-Real-IP {remote_host}
	}
}
```

## 生产部署

镜像在本地构建并推送到阿里云 ACR，服务器只拉取成品镜像运行。`deploy/docker-compose.prod.yml` 假设 Caddy 与 PostgreSQL 容器都在 `space-ludo_default` Docker 网络中，并且应用容器名是 `meetzestme-app`。

```bash
# 本地构建 linux/amd64 镜像并推送到 ACR（阿里云 ACR 需要关闭 provenance/sbom）
docker buildx build -f deploy/Dockerfile --platform linux/amd64 --provenance=false --sbom=false \
  --build-arg NODE_IMAGE=docker.1ms.run/library/node:24-alpine \
  --build-arg GO_IMAGE=docker.m.daocloud.io/library/golang:1.27.5-alpine \
  --build-arg ALPINE_IMAGE=docker.1ms.run/library/alpine:3.22 \
  -t <ACR>/<namespace>/meetzestme:<tag> --push .

# 服务器上准备 /root/meetzestme/config.yaml（权限 600）以及 deploy/.env：
# MEETZESTME_IMAGE=<ACR>/<namespace>/meetzestme:<tag>
sudo chown 10001:10001 /root/meetzestme/config.yaml
sudo chmod 600 /root/meetzestme/config.yaml
cd /root/meetzestme
docker compose -f deploy/docker-compose.prod.yml pull app
docker compose -f deploy/docker-compose.prod.yml up -d --no-build

# 将 deploy/meetzestme.caddy 复制到 Caddy 的 host-extra 目录后校验并重载
docker exec space-ludo-caddy-1 caddy validate --config /etc/caddy/Caddyfile
docker exec space-ludo-caddy-1 caddy reload --config /etc/caddy/Caddyfile
```

## 测试

```bash
go test ./...
go vet ./...
npm --prefix web test
npm --prefix web run build

# 可选：额外对 PostgreSQL 执行并发额度测试
TEST_POSTGRES_DSN='host=127.0.0.1 user=postgres dbname=meetzestme_test port=5432 sslmode=disable' go test -run TestQuotaReservationConcurrentPostgres -v
```

## 资源署名

- 预设与重新生成的头像均基于 DiceBear [Adventurer](https://www.dicebear.com/styles/adventurer/) 风格（作者 Lisa Wischofsky），遵循 CC BY 4.0；署名信息保留在预设 SVG 的 metadata 与生成头像的 desc 中。
- 字体为 DM Sans 与 Instrument Serif，遵循 SIL Open Font License。
