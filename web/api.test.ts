import type { SearchOptions } from './types.ts'
import type { ChatPacket } from './api.ts'
import assert from 'node:assert/strict'
import { afterEach, test } from 'node:test'

Object.defineProperty(globalThis, 'localStorage', { value: null, writable: true, configurable: true })
const { ApiError, multipleCities, parseIntentContent, requestFollowups, session, streamLocalChat, streamPlatformChat, syncLocalChat, testLocalAIConnection } = await import('./api.ts')

test('跨城选项只在已选出发地跨市时显示', () => {
  const place = (City: string) => ({ City, Location: '116.4,39.9' })
  assert.equal(multipleCities([]), false)
  assert.equal(multipleCities([{ City: '', Location: '' }, place('110101')]), false)
  assert.equal(multipleCities([place('500101'), place('500229')]), false)
  assert.equal(multipleCities([place('330106'), place('330108')]), false)
  assert.equal(multipleCities([place('330106'), place('330108'), place('330203')]), true)
  assert.equal(multipleCities([place('469001'), place('469002')]), true)
})

const originalFetch = globalThis.fetch

afterEach(() => {
  globalThis.fetch = originalFetch
})

function installBrowser(handler: typeof fetch) {
  const store = new Map<string, string>()
  globalThis.localStorage = {
    get length() {
      return store.size
    },
    clear() {
      store.clear()
    },
    key(index) {
      return [...store.keys()][index] ?? null
    },
    getItem(key) {
      return store.get(key) ?? null
    },
    setItem(key, value) {
      store.set(key, String(value))
    },
    removeItem(key) {
      store.delete(key)
    },
  }
  session.token = 'server-login-token'
  session.localAI = {
    enabled: true,
    url: 'https://model.example/v1',
    key: 'personal-secret-key',
    model: 'test-model',
  }
  globalThis.fetch = handler
}

function providerJSON(content: string, finishReason = 'stop') {
  return new Response(
    JSON.stringify({
      choices: [{ finish_reason: finishReason, message: { role: 'assistant', content } }],
    }),
    { status: 200, headers: { 'content-type': 'application/json' } },
  )
}

function mcpOutput(names: string[], plan: number) {
  return new Response(
    JSON.stringify({
      jsonrpc: '2.0',
      id: 1,
      result: { structuredContent: { plan, venues: names.map((地点) => ({ 地点 })), sort: 'balanced' } },
    }),
    { status: 200, headers: { 'content-type': 'application/json' } },
  )
}

function sseAnswer(answer: string) {
  const packet = JSON.stringify({ choices: [{ delta: { content: answer } }] })
  return new Response(`data: ${packet}\n\ndata: [DONE]\n\n`, {
    status: 200,
    headers: { 'content-type': 'text/event-stream' },
  })
}

interface MockRequest {
  url: string
  headers: Headers
  body: {
    messages?: { role: string; content: string }[]
    model?: string
    stream?: boolean
    response_format?: { type: string }
    thinking?: { type: string }
    enable_thinking?: boolean
    reasoning_effort?: string
    max_completion_tokens?: number
    max_tokens?: number
    method?: string
    params?: { name: string; arguments: Partial<SearchOptions> & { plan?: number; refresh?: boolean; newChat?: boolean; copyHistory?: boolean } }
    plan?: number
    chat?: number
    localId?: string
  }
}

function mockChat({
  intents,
  fallbackOnResponseFormat = false,
  answer = '推荐测试地点',
  venues = ['测试地点'],
  suggestions = ['哪个更合适？', '换一批'],
}: {
  intents: string[]
  fallbackOnResponseFormat?: boolean
  answer?: string | Response
  venues?: string[]
  suggestions?: string[] | null
}) {
  const state = {
    provider: [] as MockRequest[],
    mcp: [] as MockRequest[],
    api: [] as MockRequest[],
    intents: [...intents],
  }
  installBrowser(async (url, init = {}) => {
    const target = String(url)
    const headers = new Headers(init.headers)
    assert.equal(typeof init.body, 'string')
    const body: MockRequest['body'] = JSON.parse(String(init.body))
    if (target.includes('/local-chat')) {
      state.api.push({ url: target, headers, body })
      return new Response(JSON.stringify({ id: 9 }), { status: 200, headers: { 'content-type': 'application/json' } })
    }
    if (target.includes('/suggest')) {
      state.api.push({ url: target, headers, body })
      return new Response(JSON.stringify({ followups: suggestions || [] }), {
        status: 200,
        headers: { 'content-type': 'application/json' },
      })
    }
    if (target.includes('/chat/completions')) {
      state.provider.push({ url: target, headers, body })
      if (body.stream) return typeof answer === 'string' ? sseAnswer(answer) : answer
      if (fallbackOnResponseFormat && body.response_format && state.provider.length === 1) {
        return new Response(JSON.stringify({ error: { message: 'response_format unsupported' } }), {
          status: 400,
          headers: { 'content-type': 'application/json' },
        })
      }
      return providerJSON(state.intents.shift() ?? '{}')
    }
    if (target.includes('/mcp/')) {
      state.mcp.push({ url: target, headers, body })
      if (body.method === 'tools/call') {
        const params = body.params
        assert(params)
        return mcpOutput(venues, params.name === 'current_venues' || params.arguments.reuse ? 17 : 18)
      }
      return new Response(
        JSON.stringify({ jsonrpc: '2.0', id: 1, result: { protocolVersion: '2025-06-18' } }),
        { status: 200, headers: { 'content-type': 'application/json' } },
      )
    }
    throw new Error(`unexpected fetch: ${target}`)
  })
  return state
}

function testEvent(options: Partial<SearchOptions> = {}) {
  return {
    ID: 42,
    ActivePlan: 17,
    Title: '测试聚会',
    Guests: [{ Place: { Location: '116.400000,40.000000' } }],
    Chats: [],
    Result: {
      Options: {
        keyword: '美食',
        count: 5,
        sort: 'balanced',
        minRating: 0,
        minCost: 0,
        maxCost: 0,
        traffic: true,
        departure: '',
        ...options,
      },
      Candidates: [{ Place: { Name: '旧候选店' } }],
    },
  }
}

function baseOptions(overrides: Partial<SearchOptions> = {}) {
  return {
    keyword: '美食',
    count: 5,
    sort: 'balanced',
    minRating: 0,
    minRatingExclusive: false,
    minCost: 0,
    minCostExclusive: false,
    maxCost: 0,
    maxCostExclusive: false,
    traffic: true,
    departure: '',
    ...overrides,
  }
}

function toolCall(state: ReturnType<typeof mockChat>) {
  const params = state.mcp.find((request) => request.body.method === 'tools/call')?.body.params
  assert(params, 'expected a tools/call request')
  return params
}

test('connection test uses only the draft provider settings and leaves the saved model intact', async () => {
  const { provider, mcp } = mockChat({ intents: ['OK'] })
  const saved = session.localAI
  const draft = { enabled: true, url: 'https://draft.example/', key: 'draft-key', model: 'draft-model' }
  await testLocalAIConnection(draft, new AbortController().signal)
  assert.equal(provider.length, 1)
  assert.equal(provider[0].url, 'https://draft.example/v1/chat/completions')
  assert.equal(provider[0].headers.get('Authorization'), 'Bearer draft-key')
  assert.deepEqual(provider[0].body, {
    model: draft.model,
    messages: [{ role: 'user', content: '请只回复 OK' }],
    stream: false,
    max_tokens: 128,
  })
  assert.equal(mcp.length, 0)
  assert.deepEqual(session.localAI, saved)
})

test('connection test rejects empty replies and avoids displaying provider error bodies', async () => {
  const signal = new AbortController().signal
  installBrowser(async () => providerJSON('  '))
  await assert.rejects(testLocalAIConnection(session.localAI, signal), /没有返回有效/)
  installBrowser(async () => new Response(JSON.stringify({ error: { message: 'personal-secret-key' } }), { status: 401 }))
  await assert.rejects(testLocalAIConnection(session.localAI, signal), (error: Error) => {
    assert.match(error.message, /401/)
    assert.doesNotMatch(error.message, /personal-secret-key/)
    return true
  })
})

test('parseIntentContent strictly validates the structured schema', () => {
  const patch = parseIntentContent(
    JSON.stringify({
      keyword: '美食',
      keywords: ['亚舍汤泉', 'V汤泉'],
      sort: 'mean',
      reuse: true,
      constraints: {
        minRating: { value: 4.5 },
        minCost: { value: 60, exclusive: true },
        maxCost: { clear: true },
      },
      inferred: { minRating: 4 },
    }),
  )
  assert.equal(patch.keyword, '美食')
  assert.deepEqual(patch.keywords, ['亚舍汤泉', 'V汤泉'])
  assert.equal(patch.constraints.minCost?.exclusive, true)
  assert.equal(patch.constraints.maxCost?.clear, true)
  assert.equal(patch.inferred.minRating, 4)

  const invalid = [
    '',
    '```json\n{}\n```',
    '{} trailing',
    '[]',
    '{"unknown":true}',
    '{"intent":"oops"}',
    '{"preferences":{"phone":"123"}}',
    '{"preferences":{"area":false}}',
    '{"minCost":60}',
    '{"constraints":{"minRating":{"value":5.1}}}',
    '{"constraints":{"minRating":{"value":0}}}',
    '{"constraints":{"minRating":{"value":4.5,"clear":true}}}',
    '{"constraints":{"minRating":{"clear":false}}}',
    '{"constraints":{"maxCost":{"value":120,"exclusive":"yes"}}}',
    '{"inferred":{"minRating":0}}',
    '{"sort":"fastest"}',
    '{"departure":"25:00"}',
    '{"reuse":"true"}',
    '{"dependsOnHistory":"false"}',
    '{"keywords":"亚舍汤泉"}',
    '{"keywords":null}',
    '{"keywords":[]}',
    '{"keywords":["亚舍汤泉",1]}',
    '{"keywords":["亚舍汤泉",""]}',
    '{"keywords":["A","B","C","D","E","F"]}',
  ]
  for (const raw of invalid) {
    assert.throws(() => parseIntentContent(raw), ApiError, raw)
  }
})

test('local planning and recommendations share four turns, including personal replies', async () => {
  const venues = ['甲店(北店)', '乙店', '丙店', '丁店', '戊店', '己店']
  const answer = '我会选「甲店（北店）」，「乙店」和「丙店」也不错。'
  const state = mockChat({ intents: ['{"reuse":true}'], venues, answer })
  const chats = [1, 2, 3, 4, 5].map((time) => ({
    time,
    plan: 17,
    uid: 1,
    name: '小明',
    avatar: '',
    model: 'test-model',
    local: time === 5,
    question: '问题' + time,
    answer: '回答' + time,
  }))
  const event = { ...testEvent({ count: 8 }), Chats: chats }
  const question = '这几家选哪家？'
  let streamed = ''
  const result = await streamLocalChat(event, question, baseOptions({ count: 8 }), (packet) => {
    if (packet.text) streamed += packet.text
  })
  assert.equal(state.provider.length, 2)
  for (const { body } of state.provider) {
    const messages = body.messages
    assert(messages)
    assert.equal(messages[0].role, 'system')
    assert.deepEqual(
      messages.slice(1, -1),
      chats.slice(1).flatMap((turn) => [
        { role: 'user', content: turn.question },
        { role: 'assistant', content: turn.answer },
      ]),
    )
    const last = messages[messages.length - 1]
    assert.equal(last.role, 'user')
    const data = JSON.parse(last.content)
    assert.equal(data.需求, question)
    assert.equal('最近对话' in data, false)
    if (body.stream) {
      assert.equal(data.意图, 'followup')
      assert.equal(data.推荐数量, 6)
      assert.deepEqual(
        data.候选,
        venues.map((地点) => ({ 地点 })),
      )
    }
  }
  assert.equal(result.answer, answer)
  assert.equal(streamed, result.answer)
})

test('local model sends JSON mode and cannot current_venues around new filters', async () => {
  const state = mockChat({
    intents: [
      JSON.stringify({
        reuse: true,
        constraints: {
          minCost: { value: 60 },
          maxCost: { value: 120 },
          minRating: { value: 4.5 },
        },
      }),
    ],
  })
  await streamLocalChat(
    testEvent(),
    '刚才这些只要人均60-120、评分4.5以上',
    baseOptions(),
    () => {},
    {},
  )
  const planner = state.provider[0]
  assert.deepEqual(planner.body.response_format, { type: 'json_object' })
  assert.equal('tools' in planner.body, false)
  assert.equal(planner.headers.get('Authorization'), 'Bearer personal-secret-key')

  const call = toolCall(state)
  assert.equal(call.name, 'find_venues')
  assert.equal(call.arguments.minCost, 60)
  assert.equal(call.arguments.maxCost, 120)
  assert.equal(call.arguments.minRating, 4.5)
  assert.equal(call.arguments.reuse, false)
  assert.equal(call.arguments.copyHistory, true)

  const serializedMCP = JSON.stringify(state.mcp)
  assert.equal(serializedMCP.includes('personal-secret-key'), false)
  assert(state.mcp.every((request) => request.headers.get('Authorization') === 'Bearer server-login-token'))
})

test('local model preserves manual settings over model inference', async () => {
  const state = mockChat({
    intents: [
      JSON.stringify({
        reuse: true,
        inferred: { minCost: 50, maxCost: 100 },
      }),
    ],
  })
  await streamLocalChat(
    testEvent({ minCost: 70, maxCost: 150 }),
    '找个地方坐坐',
    baseOptions({ minCost: 80, maxCost: 120 }),
    () => {},
    { minCost: true, maxCost: true },
  )
  let call = toolCall(state)
  assert.equal(call.name, 'find_venues')
  assert.equal(call.arguments.minCost, 80)
  assert.equal(call.arguments.maxCost, 120)
  assert.equal(call.arguments.reuse, false)
})

test('explicit clear overrides manual budget and strict bound is forwarded', async () => {
  const state = mockChat({
    intents: [
      JSON.stringify({
        reuse: true,
        constraints: {
          minCost: { clear: true },
          maxCost: { value: 120, exclusive: true },
        },
      }),
    ],
  })
  await streamLocalChat(
    testEvent({ minCost: 70, maxCost: 150 }),
    '人均低于120，最低不限',
    baseOptions({ minCost: 80, maxCost: 150 }),
    () => {},
    { minCost: true, maxCost: true },
  )
  const call = toolCall(state)
  assert.equal(call.name, 'find_venues')
  assert.equal(call.arguments.minCost, 0)
  assert.equal(call.arguments.minCostExclusive, false)
  assert.equal(call.arguments.maxCost, 120)
  assert.equal(call.arguments.maxCostExclusive, true)
})

test('unchanged results may use current_venues without filtering bypass', async () => {
  const state = mockChat({
    intents: [JSON.stringify({ reuse: true })],
  })
  await streamLocalChat(testEvent({ maxCost: 120 }), '刚才这些哪个好？', baseOptions({ maxCost: 120 }), () => {}, {})
  const call = toolCall(state)
  assert.equal(call.name, 'current_venues')
  assert.deepEqual(call.arguments, { plan: 17 })
})

test('个人模型被过滤的部分回答不能作为完整对话返回', async () => {
  const stream = new Response(
    'data: {"choices":[{"delta":{"content":"半句"}}]}\n\ndata: {"choices":[{"finish_reason":"content_filter"}]}\n\ndata: [DONE]\n\n',
    { headers: { 'content-type': 'text/event-stream' } },
  )
  for (const answer of [stream, providerJSON('半句', 'content_filter')]) {
    mockChat({ intents: ['{"intent":"search","keyword":"KTV"}'], answer })
    await assert.rejects(streamLocalChat(testEvent(), '找KTV', baseOptions(), () => {}), /安全过滤/)
  }
})

test('local JSON mode falls back once when response_format is rejected', async () => {
  const state = mockChat({
    intents: [JSON.stringify({ keyword: '美食', constraints: { minCost: { value: 60 } } })],
    fallbackOnResponseFormat: true,
  })
  const calls: string[] = []
  await streamLocalChat(testEvent(), '人均60以上', baseOptions(), (packet) => {
    if (packet.text) calls.push(packet.text)
  })
  const planners = state.provider.filter((request) => !request.body.stream)
  assert.equal(planners.length, 2)
  assert.equal('response_format' in planners[0].body, true)
  assert.equal('response_format' in planners[1].body, false)
  assert.equal(toolCall(state).name, 'find_venues')
  assert.equal(calls.join(''), '推荐测试地点')
})

test('个人模型按接口和模型选择 JSON Mode 与推理开关', async () => {
  for (const [url, model, base, mode, extra] of [
    ['https://ai.muzimu.cn', 'moonshot-cn/kimi-k2.6', '/v1', true, { thinking: { type: 'disabled' } }],
    ['https://ai.muzimu.cn', 'moonshot-cn/kimi-k2.7-code', '/v1', true, {}],
    ['https://ai.muzimu.cn', 'auto/kimi-k3.1-pro-highspeed', '/v1', true, { reasoning_effort: 'low' }],
    ['https://ai.muzimu.cn', 'antmaas/glm-5.4', '/v1', true, { reasoning_effort: 'low' }],
    ['https://ai.muzimu.cn', 'antmaas/deepseek-flash', '/v1', true, { thinking: { type: 'disabled' }, reasoning_effort: 'none' }],
    ['https://api.deepseek.com', 'deepseek-v4-flash', '/v1', true, { thinking: { type: 'disabled' } }],
    ['https://api.moonshot.cn', 'kimi-k2.5', '/v1', true, { thinking: { type: 'disabled' } }],
    ['https://api.moonshot.ai', 'kimi-k3', '/v1', true, { reasoning_effort: 'low' }],
    ['https://api.moonshot.cn', 'moonshot-v1-8k', '/v1', true, {}],
    ['https://dashscope.aliyuncs.com', 'qwen-plus', '/compatible-mode/v1', true, { enable_thinking: false }],
    ['https://dashscope.aliyuncs.com', 'qwq-32b', '/compatible-mode/v1', false, {}],
    ['https://api.anthropic.com', 'claude-sonnet-4-5', '/v1', false, {}],
    ['https://api.openai.com', 'gpt-5', '/v1', true, {}],
    ['https://openrouter.ai', 'deepseek/deepseek-v4-flash', '/api/v1', true, {}],
    ['https://open.bigmodel.cn/api/paas/v4', 'glm-4.5', '', true, {}],
    ['https://generativelanguage.googleapis.com', 'gemini-2.5-flash', '/v1beta/openai', true, {}],
  ] as const) {
    const state = mockChat({ intents: ['{"intent":"search","keyword":"KTV"}'] })
    session.localAI = { ...session.localAI, url, model }
    await streamLocalChat(testEvent(), '找KTV', baseOptions(), () => {})
    const [planner, guide] = state.provider
    assert.equal(planner.url, url + base + '/chat/completions')
    assert.equal(planner.body.model, model)
    assert.deepEqual(planner.body.response_format, mode ? { type: 'json_object' } : undefined, model)
    assert.equal(guide.body.response_format, undefined)
    const fields = ['thinking', 'enable_thinking', 'reasoning_effort']
    const reasoning = (body: Record<string, unknown>) => Object.fromEntries(Object.entries(body).filter(([key]) => fields.includes(key)))
    assert.deepEqual(reasoning(planner.body), extra, model)
    assert.deepEqual(reasoning(guide.body), extra, model)
    if (model === 'gpt-5') assert.equal(planner.body.max_completion_tokens, 1200)
  }
})

test('个人模型 JSON 输出无效时去掉 response_format 重试意图', async () => {
  for (const invalid of ['   ', '{bad json', '{"dependsOnHistory":"true"}']) {
    const state = mockChat({ intents: [invalid, '{"intent":"search","keyword":"KTV"}'] })
    session.localAI = { ...session.localAI, url: 'https://api.moonshot.cn/v1', model: 'kimi-k2.5' }
    await streamLocalChat(testEvent(), '找KTV', baseOptions(), () => {})
    assert.equal(state.provider.length, 3)
    const { response_format, ...base } = state.provider[0].body
    assert.ok(response_format && base.thinking)
    assert.deepEqual(state.provider[1].body, base)
    assert.equal(state.mcp.filter((req) => req.body.method === 'tools/call').length, 1)
  }
})

test('个人模型鉴权失败、限流和服务故障直接返回错误', async () => {
  for (const status of [401, 403, 429, 500]) {
    let calls = 0
    installBrowser(async () => {
      calls++
      return new Response('', { status })
    })
    await assert.rejects(streamLocalChat(testEvent(), '找KTV', baseOptions(), () => {}), ApiError)
    assert.equal(calls, 1)
  }
})

test('invalid local model JSON does not call MCP', async () => {
  const state = mockChat({
    intents: ['```json\n{"keyword":"美食"}\n```', 'bad json'],
  })
  await assert.rejects(
    streamLocalChat(testEvent(), '找好吃的', baseOptions(), () => {}, {}),
    ApiError,
  )
  assert.equal(state.provider.length, 2)
  assert.equal(state.mcp.length, 0)
})

test('new plans default to five despite a legacy two-place plan and respect manual counts', async () => {
  const event = { ...testEvent({ count: 2 }), Preferences: { avoid: '花生' } }
  const venues = ['甲店', '乙店', '丙店', '丁店', '戊店', '己店']
  const state = mockChat({
    intents: ['{"intent":"search","keyword":"自助餐","reuse":true,"preferences":{"area":"西单"}}'],
    venues,
    answer: '我会选「甲店」。',
  })
  const plans: number[] = []
  const result = await streamLocalChat(event, '自助餐', baseOptions({ count: 2 }), (packet) => {
    if (packet.plan) plans.push(Number(packet.plan))
  }, {})
  assert.deepEqual(plans, [18])
  assert.equal(toolCall(state).arguments.count, 5)
  assert.deepEqual(result.preferences, { area: '西单' })
  assert.deepEqual(result.venueOrder, venues.slice(0, 5))
  assert.equal(result.answer, '我会选「甲店」。\n还可以看看「乙店」、「丙店」、「丁店」、「戊店」。')

  const manual = mockChat({ intents: ['{"intent":"search","keyword":"江西菜"}'] })
  await streamLocalChat(event, '江西菜', baseOptions({ count: 3 }), () => {}, { count: true })
  assert.equal(toolCall(manual).arguments.count, 3)
})

test('个人模型只在新方案依赖前文时复制服务端和本机记录', async () => {
  const event = testEvent({ keyword: 'KTV' })
  const constraints = { maxCost: { value: 80 } }
  for (const [question, patch, expected] of [
    ['找室内羽毛球馆', { intent: 'search', keyword: '羽毛球馆' }, false],
    ['人均不超过80', { intent: 'refine', constraints, dependsOnHistory: true }, true],
    ['找人均不超过80的KTV', { intent: 'refine', constraints, dependsOnHistory: false }, false],
    ['按刚才的预算找羽毛球馆', { intent: 'search', keyword: '羽毛球馆', dependsOnHistory: true }, true],
  ] as const) {
    const state = mockChat({ intents: [JSON.stringify(patch)] })
    let copyHistory
    await streamLocalChat(event, question, baseOptions(), (packet) => {
      if (packet.plan) copyHistory = packet.copyHistory
    }, {})
    assert.equal(toolCall(state).arguments.copyHistory, expected, question)
    assert.equal(copyHistory, expected, question)
  }
})

test('a fresh personal chat starts without a plan and defaults to shortest average time', async () => {
  const state = mockChat({ intents: ['{"intent":"search","keyword":"羽毛球"}'] })
  const event = { ...testEvent(), ActivePlan: 0, Result: null, NewChat: true }
  await streamLocalChat(event, '打羽毛球', {}, () => {}, {})
  const args = toolCall(state).arguments
  assert.equal(args.plan, 0)
  assert.equal(args.newChat, true)
  assert.equal(args.sort, 'mean')
})

test('sorting keeps the two-place plan, while refreshing requests five new candidates', async () => {
  const event = { ...testEvent({ count: 2 }), Preferences: { facilities: '无障碍' } }
  const sort = mockChat({ intents: [] })
  const sorted = await streamLocalChat(event, '按评分排序', baseOptions(), () => {}, {})
  assert.equal(sort.provider.length, 0)
  assert.equal(sorted.plan, 17)
  assert.equal(toolCall(sort).arguments.count, 2)
  assert.equal(toolCall(sort).arguments.reuse, true)

  const refresh = mockChat({ intents: [] })
  const refreshed = await streamLocalChat(event, '换一批', baseOptions(), () => {}, {})
  assert.equal(refresh.provider.length, 1)
  assert.equal(refreshed.plan, 18)
  assert.deepEqual(refreshed.preferences, event.Preferences)
  assert.equal(toolCall(refresh).arguments.refresh, true)
  assert.equal(toolCall(refresh).arguments.copyHistory, true)
  assert.equal(toolCall(refresh).arguments.count, 5)
})

test('你可能想问改由平台接口生成，不再调用个人模型', async () => {
  const suggestions = ['哪家人均更便宜？', '「甲店」和「乙店」哪个更合适？']
  const state = mockChat({
    intents: ['{"intent":"search","keyword":"自助餐"}'],
    venues: ['甲店', '乙店'],
    suggestions,
    answer: '推荐「甲店」和「乙店」',
  })
  const packets: ChatPacket[] = []
  const result = await streamLocalChat(testEvent(), '找自助餐', baseOptions(), (packet) => packets.push(packet), {})
  assert.equal(state.provider.length, 2)
  assert.equal(state.provider.some((item) => item.body.messages?.[0]?.content.includes('最可能想问')), false)
  assert.equal(packets.some((packet) => 'followups' in packet), false)
  assert.equal(result.answer, '推荐「甲店」和「乙店」')
  const chatId = await syncLocalChat(42, {
    localId: 'local-1', plan: result.plan, question: '找自助餐', answer: result.answer, model: result.model,
    intent: result.intent, venueOrder: result.venueOrder, preferences: result.preferences,
    preferenceChanges: result.preferenceChanges, time: 1, uid: 1, name: '小明', avatar: '', local: true,
  })
  assert.equal(chatId, 9)
  assert.equal(state.api.find((item) => item.url.includes('/local-chat'))?.body.plan, result.plan)
  assert.deepEqual(await requestFollowups(42, chatId), suggestions)
  assert.deepEqual(state.api.find((item) => item.url.includes('/suggest'))?.body, { chat: 9 })
})

test('追问现有候选时忽略模型返回的筛选条件', async () => {
  const state = mockChat({
    intents: [JSON.stringify({ intent: 'followup', constraints: { maxCost: { value: 120 } } })],
  })
  await streamLocalChat(
    testEvent({ maxCost: 80 }),
    '人均一百二以内的有哪几家？',
    baseOptions({ maxCost: 80 }),
    () => {},
    {},
  )
  assert.equal(toolCall(state).name, 'current_venues')
})

test('取消请求会中止平台流式回答', async () => {
  let received: AbortSignal | undefined
  installBrowser((_url, init) => {
    received = init?.signal ?? undefined
    return new Promise<Response>((_resolve, reject) => {
      init?.signal?.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')))
    })
  })
  const controller = new AbortController()
  const pending = streamPlatformChat(
    42,
    { Plan: 17, Question: '找KTV', Model: 'test-model', Options: { ...baseOptions(), reuse: false }, Manual: {} },
    () => {},
    controller.signal,
  )
  controller.abort()
  await assert.rejects(pending)
  assert.equal(received?.aborted, true)
})

test('取消个人模型请求会中止连接且不伪装成网络错误', async () => {
  installBrowser(
    (_url, init) =>
      new Promise<Response>((_resolve, reject) => {
        init?.signal?.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')))
      }),
  )
  const controller = new AbortController()
  const pending = streamLocalChat(testEvent(), '找KTV', baseOptions(), () => {}, {}, controller.signal)
  controller.abort()
  await assert.rejects(pending, (error: unknown) => error instanceof DOMException && error.name === 'AbortError')
})
