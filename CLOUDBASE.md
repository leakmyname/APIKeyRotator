# CloudBase 多账号轮询

在原有代理能力之上，加了一套专门给腾讯云开发（CloudBase）模型用的账号池。

## 为什么需要它

CloudBase 的模型接口（`https://<env_id>.api.tcloudbasegateway.com/v1/ai/cloudbase`）不认 API Key：
直接拿 API Key 打，要么 403 `AI_CHANNEL_NOT_ALLOWED`，要么扣的不是成长计划赠送额度。
要按"控制台来源"的身份调用，需要用控制台登录态换出来的用户 token（`client_type=client_user`）。

token 只有 2 小时有效期，refresh_token 还是一次性的，用掉就废。所以：

- 每个账号 = 一个环境 + 一份控制台 cookie
- 服务自己管 token：快过期就用 refresh_token 换，换不动就用 cookie 重新登录
- 多个账号轮着用，一个被限流（429）就换下一个

## 怎么用

### 1. 在页面上加账号

菜单进「CloudBase 账号」→「添加账号」，填三样：

| 字段 | 说明 |
|---|---|
| 备注 | 用来区分账号，随便起 |
| 环境 ID | 比如 `miniappai-d2g5772h7f11b907a`，填了会自动拼出 API 地址 |
| 控制台 Cookie | 浏览器登录 `tcb.cloud.tencent.com` 后，F12 里整条复制 |

「请求头伪装」默认已经填好官方 SDK 的那套头，一般不用动：

```json
{
  "User-Agent": "adapter-node/@cloudbase/js-sdk/3.11.4",
  "X-SDK-Version": "@cloudbase/js-sdk/3.11.4",
  "X-TCB-Source": ",tencentcloud"
}
```

页面上的每个账号都能单独点「测试」（真调一次模型）、「刷 token」（强制重新登录）、
「编辑」、「删除」，也可以单独停用。

### 2. 调用

接口地址 `http://<host>/cb/v1`，和 OpenAI 兼容，路径原样透传：

```bash
curl http://127.0.0.1:8000/cb/v1/chat/completions \
  -H "Authorization: Bearer $GLOBAL_PROXY_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"hy4-flash","messages":[{"role":"user","content":"你好"}],"stream":true}'
```

认证方式和原有代理一致：`Authorization: Bearer <GLOBAL_PROXY_KEY>`，或者把 `api_key` 放进请求体
（会被自动摘掉再转发）。

流式请求直接透传 SSE，不用等上游全部生成完。

响应头里会带 `X-CloudBase-Account: <id>`，能看出这次是哪个账号服务的。

## 换号规则

| 上游返回 | 处理 |
|---|---|
| 200 | 成功，记一次成功，清掉冷却 |
| 429 限流 | 换下一个账号；这个账号冷却 60 秒，连失败多次最长 5 分钟 |
| 401 | 先强制刷一次 token 再试同一个账号；还是不行就换号，冷却 30 秒 |
| 403 | 换号，冷却 30 秒 |
| 5xx / 网络错误 | 换号，冷却 20 秒 |
| 400 之类的参数错误 | 不换号，原样把错误返回给客户端 |

所有账号都失败时返回 502，body 里带最后一次的 `last_status` 和 `last_error`。

## cookie 怎么拿

1. 浏览器登录 `https://tcb.cloud.tencent.com/dev`，切到目标环境
2. F12 → Network → 任意请求 → Request Headers → `Cookie`，整条复制
3. 至少要包含 `uin`、`skey`、`ownerUin` 三个字段

cookie 里必须有 `skey`，缺了会报 `VERIFY_USER_FAILED`。

## 已知的坑

- **cookie 会过期**。控制台登录态一般几天到几周，重新登录后要把新 cookie 更新到页面上，
  不然 token 过期后就续不上了。
- **refresh_token 是一次性的**。用掉之后旧的立刻作废（报 `has been refresh at ...`），
  所以服务每次刷新都会把新的存进数据库。如果控制台页面自己也在刷同一个 token，两边会互相踢，
  出现这种提示时重新登一次控制台即可。
- **账号绑环境**。A 环境的 token 打 B 环境会 401 `Provided authorization does not match current EnvID`，
  这是正常行为。
- **额度有延迟**。成长计划赠送额度要过几个小时才反映到资源包余额，别拿余额判断能不能用，
  看接口返回码更准。

## 模型可用性

取决于环境和模型开关。本项目开发时实测（个人版环境）：

| 模型 | 结果 |
|---|---|
| `hy4-flash` `hy4` `hy3` `hy4-preview` `deepseek-v4.1-flash` `deepseek-v4-flash` | 可用 |
| `glm-5.2` `kimi-k2.6` | 403 `模型未开启套餐抵扣` |

生图走 `POST /cb/v1/wand/hunyuan-image/v35-generation`，body 里 `model` 填 `hy-image-v3.5-preview`，
`messages` 里放提示词。

## 相关文件

| 文件 | 作用 |
|---|---|
| `backend/internal/models/cloudbase.go` | 账号表结构、默认伪装头 |
| `backend/internal/services/cloudbase_auth.go` | refresh_token / cookie 换 token |
| `backend/internal/services/cloudbase_pool.go` | 挑账号、记成败、冷却 |
| `backend/internal/handlers/cloudbase_proxy.go` | 转发 + 换号 + 流式透传 |
| `backend/internal/handlers/cloudbase_admin.go` | 账号增删改查、测试、刷 token |
| `frontend/src/views/CloudBase.vue` | 管理页面 |
