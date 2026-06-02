# ZhiMu 改进建议文档

> 本文档基于对项目源码的完整审查，按优先级从高到低列出了各个维度的改进建议。
> 每个建议包含：问题描述、影响范围、建议方案、参考代码示例。

---

## 目录

1. [架构层面](#1-架构层面)
2. [AI 模块](#2-ai-模块)
3. [错误处理策略](#3-错误处理策略)
4. [测试体系](#4-测试体系)
5. [配置与安全](#5-配置与安全)
6. [主循环与生命周期](#6-主循环与生命周期)
7. [弹幕模块](#7-弹幕模块)
8. [日志与可观测性](#8-日志与可观测性)
9. [依赖管理](#9-依赖管理)
10. [文档与社区](#10-文档与社区)

---

## 1. 架构层面

### 1.1 缺少统一的 Context 传递机制

**问题描述**：
当前项目中没有任何 `context.Context` 的传递。AI 请求使用的是 `context.Background()`（`AI/enter.go:160`），主循环是一个无限 `for` 循环，没有任何取消机制。一旦 AI API 响应缓慢（比如模型服务卡顿 30 秒），用户输入 `exit` 也无法及时退出，因为 `fmt.Scanln` 是阻塞的，而 AI 请求也在阻塞。

**影响范围**：
- `main.go` 主循环
- `AI/enter.go` 中的 `sendToAI` 函数
- `flags/flags.go` 中的 `ConnectTest`

**建议方案**：
1. 在 `main()` 函数入口创建带取消的 context：

```go
ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
defer cancel()
```

2. 将 `ctx` 传递到 AI 请求中，替换 `context.Background()`：

```go
resp, err := client.CreateChatCompletion(ctx, openai.ChatCompletionRequest{...})
```

3. 主循环改为监听 context 取消：

```go
for {
    select {
    case <-ctx.Done():
        logrus.Info("程序正在优雅退出...")
        return
    default:
    }
    // 原有循环体
}
```

4. 输入监听 goroutine 也需要响应 context 取消，避免 `fmt.Scanln` 永久阻塞。可以考虑用 `os.Stdin.Read()` 配合 `select` 和非阻塞读取，或者使用 `bufio.Scanner` 在单独的 goroutine 中读取并通过 channel 传递。

### 1.2 main.go 职责过重

**问题描述**：
`main.go` 中的 `main()` 函数承担了：goroutine 管理、主循环控制、截图调用、AI 调用、弹幕发送等多项职责。按照 Go 项目的最佳实践，`main.go` 应该只做组件装配和启动，业务逻辑应该下放到对应的包中。

**影响范围**：
- `main.go:28-72`

**建议方案**：
将主循环抽取为一个 `Runner` 或 `App` 结构体：

```go
// core/app.go
type App struct {
    ctx    context.Context
    cancel context.CancelFunc
    config *config.Config
}

func (a *App) Run() error {
    for {
        select {
        case <-a.ctx.Done():
            return a.shutdown()
        default:
        }
        if err := a.doOneCycle(); err != nil {
            logrus.Errorf("处理循环出错: %v", err)
        }
    }
}
```

`main.go` 简化为：

```go
func main() {
    app := core.NewApp(flags.ParseFlag())
    if err := app.Run(); err != nil {
        logrus.Fatal(err)
    }
}
```

### 1.3 全局变量过多

**问题描述**：
项目使用了多个包级全局变量：
- `core.Config` — 全局配置
- `core.AIClient` — AI 客户端列表（`core/enter.go` 中声明）
- `ai.HistoryRecord` — 全局历史记录管理器

这些全局状态使得：
- 单元测试难以编写（必须设置全局状态）
- 无法在同一进程中运行多个实例
- 并发安全依赖约定而非编译器保证

**建议方案**：
将这些全局变量封装到结构体中，通过依赖注入传递：

```go
type App struct {
    config    *config.Config
    aiClients []*openai.Client
    history   *ai.HistoryManager
}

func (a *App) SendToAI(msg, image string) (string, error) {
    // 使用 a.aiClients 和 a.history，不再依赖全局变量
}
```

如果全局变量的改动范围太大，可以分阶段进行：先用一个 `App` 结构体包裹全局状态，逐步迁移各模块的引用，最后删除全局变量。

---

## 2. AI 模块

### 2.1 AI 回复以 User 角色存入历史 — 关键问题

**问题描述**：
`AI/enter.go:221-224` 中，AI 的回复被以 `ChatMessageRoleUser` 的角色类型存入历史，而不是正确的 `ChatMessageRoleAssistant`：

```go
HistoryRecord.AddMessage(openai.ChatCompletionMessage{
    Role:    openai.ChatMessageRoleUser,  // 应该是 ChatMessageRoleAssistant
    Content: "观众" + conf.Name + "说" + assistantContent,
})
```

注释解释这样做是为了"避免 AI 重复同样的话"。这本质上是 prompt 设计或对话结构的问题，通过角色错位来绕过属于 hack 做法，长期会引入其他问题：

- 模型的对话统计（user vs assistant 轮次）被破坏
- 多轮对话中，模型无法区分"用户说过的"和"自己说过的"
- 当未来需要统计 token 或分析对话质量时，数据结构不可靠

**建议方案**：

1. 使用正确的角色类型：

```go
HistoryRecord.AddMessage(openai.ChatCompletionMessage{
    Role:    openai.ChatMessageRoleAssistant,
    Content: assistantContent,
    Name:    conf.Name,  // 利用 OpenAI API 的 name 字段标识角色
})
```

2. 在系统提示词中明确指示"避免重复"，例如：

```
## 弹幕生成规则
- 每次弹幕必须与之前的弹幕有不同的角度或话题
- 不要连续两次表达相同的观点
- 如果观看的是同一个画面，尝试发现新的细节
- 绝对禁止重复之前的弹幕内容
```

3. 如果重复仍然出现，可以考虑在 prompt 中加入最近 2-3 条弹幕的简要摘要，让模型知道"自己刚才说了什么"。

### 2.2 多角色策略需要权衡机制

**问题描述**：
当前 `SendToAIWithImage` 通过 `utils.RandomNum(0, len(core.AIClient)-1)` 纯随机选择一个角色。这意味着：
- 可能连续多次选中同一个角色
- 没有"角色轮转"的概念，观众看不到角色多样性
- 某些角色可能长时间未被选中

**建议方案**：

实现一个带权重的轮转策略：

```go
type PersonaSelector struct {
    mu        sync.Mutex
    lastIndex int
    weights   []int  // 权重配置，可写入 settings.yaml
}

func (ps *PersonaSelector) Next() int {
    ps.mu.Lock()
    defer ps.mu.Unlock()
    // 加权随机 + 避免连续重复
    // ...
}
```

支持配置每个角色的权重：

```yaml
ai:
  - name: 小知
    weight: 3  # 出现频率更高
  - name: 小林
    weight: 2
  - name: 小化
    weight: 1  # 偶尔出现
```

### 2.3 systemPrompt 在 TrimHistory 后丢失

**问题描述**：
`TrimHistory` 方法裁剪历史时会重置 `HistoryRecord.systemPrompt`，但裁剪后的 `HistoryRecord.HistoryMessage[0]` 使用的是初始化时的默认 system prompt，而不是当前角色对应的 prompt。这意味着当裁剪发生时，已经通过 `buildSystemPrompt` 个性化定制的 prompt 会被覆盖为初始默认值。

查看 `HistoryManager` 结构：

```go
type HistoryManager struct {
    mu             sync.Mutex
    HistoryMessage []openai.ChatCompletionMessage
    systemPrompt   string
}
```

`TrimHistory` 中写死了 `hm.systemPrompt`，但在 `sendToAI` 中构建请求时会检查 `if systemPrompt != HistoryRecord.systemPrompt` 来追加新的 system message。裁剪后，这个判断的基准值变成了裁剪时写入的 prompt，可能与实际需要的不一致。

**建议方案**：

方案 A：不在 `TrimHistory` 中替换 system prompt，而是在发送请求时始终用最新的 prompt 替换 `messages[0]`。

方案 B：每个角色维护独立的历史记录，而非所有角色共享一个 `HistoryRecord`。这会更符合"观众互不串台"的真实场景：

```go
type PersonaSession struct {
    persona  config.AI
    history  []openai.ChatCompletionMessage
}
```

### 2.4 缺少请求超时和重试

**问题描述**：
AI 请求没有设置超时时间。如果模型服务无响应，请求会一直挂起（Go 的 HTTP 客户端默认没有超时）。

**建议方案**：

在创建 OpenAI 客户端时配置超时：

```go
func InitAIClient(config *config.AI) *openai.Client {
    conf := openai.DefaultConfig(config.ApiKey)
    conf.BaseURL = config.Host
    conf.HTTPClient = &http.Client{
        Timeout: 30 * time.Second,
    }
    client := openai.NewClientWithConfig(conf)
    // ...
}
```

增加重试逻辑（建议最多 2 次重试，指数退避）：

```go
func sendToAIWithRetry(ctx context.Context, client *openai.Client, ...) (string, error) {
    const maxRetries = 2
    for i := 0; i <= maxRetries; i++ {
        result, err := sendToAI(ctx, client, ...)
        if err == nil {
            return result, nil
        }
        if i < maxRetries {
            backoff := time.Duration(1<<uint(i)) * time.Second
            logrus.Warnf("AI 请求失败，%d 秒后重试 (%d/%d)", int(backoff.Seconds()), i+1, maxRetries)
            time.Sleep(backoff)
        }
    }
    return "", fmt.Errorf("AI 请求在 %d 次重试后仍然失败", maxRetries)
}
```

### 2.5 缺少流式输出的支持

**问题描述**：
当前只在 API 返回完成后才渲染弹幕。对于较慢的模型，从发起请求到弹幕出现可能有几秒延迟。流式输出（streaming）可以逐 chunk 展示，提升"即时反应"的感觉。

**建议方案**：

考虑在后续版本中支持 `stream: true`，逐 token 渲染弹幕内容。但需要注意：
- 流式输出与当前的全量替换渲染模式不同，需要缓冲一定字符后再更新 UI
- 弹幕是一次性渲染到浮窗的，流式插入需要改变 `danmaku.Send` 的接口

---

## 3. 错误处理策略

### 3.1 错误处理策略不一致

**问题描述**：
项目中同时存在三种矛盾的处理方式：

| 位置 | 方式 | 代码 |
|---|---|---|
| `core/init.go:12` | `panic` | `panic(err)` |
| `main.go:37` | 静默跳过 | `logrus.Errorf(...); continue` |
| `AI/enter.go:164` | 返回错误 | `return "", err` |

这导致：
- 配置文件损坏时整个进程崩溃（过于严厉）
- 单次截图或 AI 失败时静默吞掉（过于宽松）
- 调用方无法感知错误的严重程度

**建议方案**：

建立统一的错误处理分层：

```
第一层：致命错误 → panic / logrus.Fatal
  - 配置文件不存在且路径无法修复
  - 所有 AI 客户端初始化均失败
  - 系统资源不足（如 GPU 内存耗尽）

第二层：可恢复错误 → 返回 error，由调用方决定
  - 单次 AI 请求失败
  - 单次截图失败
  - 单条弹幕渲染失败

第三层：降级处理 → 记录 warning，使用默认值
  - 配置项缺失但有合理默认值
  - 缓存目录不可写，回退到不落盘
```

具体改动：

1. `core/init.go` 中的 `ReadConf` 去掉 `panic`，改为返回错误：

```go
func ReadConf(path string) (*config.Config, error) {
    // ...
    if err != nil {
        return nil, fmt.Errorf("读取配置文件失败 %s: %w", path, err)
    }
    // ...
}
```

2. `main.go` 中对可恢复错误增加退避和告警计数：

```go
var consecutiveFailures int
for {
    // ...
    if err != nil {
        consecutiveFailures++
        if consecutiveFailures > 10 {
            logrus.Warnf("连续失败 %d 次，等待 30 秒后重试", consecutiveFailures)
            time.Sleep(30 * time.Second)
        }
        continue
    }
    consecutiveFailures = 0
}
```

### 3.2 截图失败后无降级策略

**问题描述**：
当截图失败时（`main.go:36`），当前轮次直接跳过。但如果截图连续失败（比如用户锁屏、切换桌面），弹幕就完全停止。可以考虑降级为"纯文本模式"——在没有截图的情况下，仅用主播输入（如果有）生成弹幕。

**建议方案**：

```go
imgData, err := screen_shot.CaptureFullScreen()
if err != nil {
    logrus.Warnf("截图失败，本轮将使用纯文本模式: %v", err)
    result, err := ai.SendToAI(msg, "") // 不传图片
    // ...
}
```

### 3.3 未检查 AI 客户端的 nil

**问题描述**：
`core/init_ai.go` 的 `InitAIClient` 函数在创建 `openai.Client` 后检查了 `client == nil`，但 `openai.NewClientWithConfig` 内部不会返回 nil — `DefaultConfig` 如果失败是 panic，`NewClientWithConfig` 总是返回非 nil 指针。因此 `if client == nil` 这个检查永远不会触发。

此外，`SendToAIWithImage` 中虽然检查了 `len(core.AIClient) == 0`，但如果某个 client 初始化时出了非 nil 但不可用的情况（比如配置了无效的 BaseURL），这个检查是无法发现的。

**建议方案**：
在初始化时增加连通性验证（当前 TODO 注释已提及），将不可用的 client 从列表中移除或标记为不可用，而非悄悄保留。

---

## 4. 测试体系

### 4.1 缺少任何自动测试

**问题描述**：
项目没有任何 `_test.go` 文件。以下模块非常适合单元测试：

| 模块 | 适合测试的内容 | 测试类型 |
|---|---|---|
| `AI/enter.go` | `buildUserContent` 的分支逻辑、`TrimHistory` 裁剪边界 | 单元测试 |
| `utils/random_num.go` | `RandomNum` 的范围正确性 | 单元测试 |
| `danmaku/enter.go` | `normalizeConfig` 默认值填充 | 单元测试 |
| `config/*.go` | YAML 反序列化的边界条件 | 单元测试 |
| `core/init.go` | 配置读取的错误处理 | 单元测试 |

**建议方案**：

先从最简单的开始。以 `buildUserContent` 为例：

```go
// AI/enter_test.go
package ai

import "testing"

func TestBuildUserContent(t *testing.T) {
    tests := []struct {
        name     string
        msg      string
        hasImage bool
        want     string
    }{
        {"纯图片模式", "", true, ImageOnlyPrompt},
        {"纯文本模式", "你好", false, UserMessagePrefix + "你好"},
        {"图文混合模式", "看这个", true, UserMessagePrefix + "看这个（附截图如下）"},
        {"空消息无图", "", false, ""},
    }
    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            got := buildUserContent(tt.msg, tt.hasImage)
            if got != tt.want {
                t.Errorf("buildUserContent(%q, %v) = %q, want %q", tt.msg, tt.hasImage, got, tt.want)
            }
        })
    }
}
```

运行：

```bash
go test ./AI/ -v -run TestBuildUserContent
```

### 4.2 HistoryManager 并发安全测试

**问题描述**：
`HistoryManager` 使用了 `sync.Mutex`，但没有测试证明它在高并发下是正确的。

**建议方案**：

```go
func TestHistoryManagerConcurrency(t *testing.T) {
    hm := NewHistoryManager("test system prompt")
    var wg sync.WaitGroup
    for i := 0; i < 100; i++ {
        wg.Add(1)
        go func(i int) {
            defer wg.Done()
            hm.AddMessage(openai.ChatCompletionMessage{
                Role:    openai.ChatMessageRoleUser,
                Content: fmt.Sprintf("message-%d", i),
            })
        }(i)
    }
    wg.Wait()
    if hm.Len() != 101 { // 1 system + 100 user
        t.Errorf("期望历史长度 101，实际 %d", hm.Len())
    }
}
```

### 4.3 建议添加 CI 配置

在项目根目录添加 `.github/workflows/test.yml`：

```yaml
name: Test
on: [push, pull_request]
jobs:
  test:
    runs-on: windows-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: '1.25'
      - run: go test ./...
      - run: go vet ./...
```

---

## 5. 配置与安全

### 5.1 ApiKey 明文存储

**问题描述**：
`settings.yaml` 中的 `apiKey` 以明文存储。当前 `config.AI` 结构体用 `json:"-"` 避开了 JSON 序列化，但 YAML 仍然明文落盘。如果用户将配置文件上传到公开仓库，密钥就会泄露。

**建议方案**：

方案 A（最低成本）：在 README 中增加醒目警告，并提供 `.gitignore` 确保 `settings.yaml` 不被提交。

方案 B（推荐）：支持从环境变量读取敏感字段：

```go
func (a *AI) GetApiKey() string {
    if a.ApiKey != "" {
        return a.ApiKey
    }
    envKey := fmt.Sprintf("ZHIMU_AI_%s_APIKEY", strings.ToUpper(a.Name))
    return os.Getenv(envKey)
}
```

方案 C（更安全）：使用 Windows DPAPI 加密存储，但这显著增加了复杂度，建议作为远期目标。

### 5.2 配置验证缺失

**问题描述**：
`ReadConf` 只做了 YAML 反序列化，没有对配置项做合法性校验。例如：
- `temperature` 是否在 0-2 之间？
- `max_tokens` 是否为负数？
- `host` 是否为合法的 URL？
- `quality` 是否在 1-100 之间？

**建议方案**：

在 `config/enter.go` 中添加 `Validate()` 方法：

```go
func (c *Config) Validate() error {
    for i, ai := range c.AI {
        if ai.Name == "" {
            return fmt.Errorf("AI[%d].name 不能为空", i)
        }
        if ai.Host == "" {
            return fmt.Errorf("AI[%d].host 不能为空", i)
        }
        if ai.Temperature < 0 || ai.Temperature > 2 {
            return fmt.Errorf("AI[%d].temperature 超出范围 [0, 2]", i)
        }
    }
    if c.ScreenShot.Quality < 1 || c.ScreenShot.Quality > 100 {
        return fmt.Errorf("screen_shot.quality 超出范围 [1, 100]")
    }
    // ...
    return nil
}
```

在 `main.go` 或 `core/init.go` 中配置读取后立即调用。

### 5.3 enable 字段未被使用

**问题描述**：
`config.AI` 有 `Enable` 字段（`yaml:"enable"`），`config.ScreenShot` 和 `config.AudioRecording` 也有 `enable` 字段。但在实际代码中：

- `core/init_ai.go` 遍历所有 AI 配置，未检查 `Enable`
- `main.go` 始终截图，未检查 `ScreenShot.Enable`

**建议方案**：
在初始化时过滤掉 `enable: false` 的条目：

```go
func InitAI() {
    AIClient = make([]*openai.Client, 0, len(Config.AI))
    for _, cfg := range Config.AI {
        if !cfg.Enable {
            logrus.Infof("AI 角色 %s 已禁用，跳过初始化", cfg.Name)
            continue
        }
        AIClient = append(AIClient, InitAIClient(&cfg))
    }
}
```

---

## 6. 主循环与生命周期

### 6.1 缺少优雅关闭机制

**问题描述**：
当前退出方式：
- 用户在终端输入 `exit` → `os.Exit(0)` 暴力退出
- 用户按 Ctrl+C → 进程被操作系统杀死

两种方式都不会：
- 等待正在进行的 AI 请求完成
- 关闭正在显示的弹幕窗口
- 刷新日志缓冲区
- 清理临时截图文件

**建议方案**：

实现完整的优雅关闭流程：

```go
func (a *App) Run() error {
    // 启动输入监听
    inputCh := make(chan string, 1)
    go a.listenInput(a.ctx, inputCh)

    for {
        select {
        case <-a.ctx.Done():
            return a.shutdown()
        case msg := <-inputCh:
            if msg == "exit" {
                return a.shutdown()
            }
            a.pendingMsg = msg
        default:
        }

        a.doOneCycle()
    }
}

func (a *App) shutdown() error {
    logrus.Info("正在关闭程序...")
    // 1. 停止新的截图触发
    // 2. 等待正在进行的 AI 请求（带超时）
    // 3. 关闭所有弹幕窗口
    // 4. 刷新日志
    return nil
}
```

### 6.2 截图间隔的随机数说明

**问题描述**：
`utils/random_num.go` 中直接使用 `rand.Intn`。Go 1.20 之后全局随机数生成器会自动做种，所以这个问题在 Go 1.25 下实际上不是问题。但显式初始化一个带锁的 `*rand.Rand` 会更清晰，也避免了全局随机源在并发下的锁竞争（虽然当前场景下单 goroutine 使用不存在竞争）。

**建议方案**：

可以维持现状（Go 1.25 auto-seed），但建议加注释说明：

```go
// RandomNum 返回 [min, max] 范围内的随机整数。
// Go 1.20+ 的全局随机源已自动做种，无需手动 rand.Seed() 调用。
func RandomNum(min, max int) int {
    return rand.Intn(max-min+1) + min
}
```

### 6.3 输入读取方式的局限

**问题描述**：
当前使用 `fmt.Scanln` 读取用户输入。这有几个问题：
- 空格会被当作分隔符截断，输入"你好 世界"只会读到"你好"
- 阻塞式读取无法与 context 取消配合
- 无法检测 EOF（管道输入场景）

**建议方案**：

改用 `bufio.Scanner`：

```go
func (a *App) listenInput(ctx context.Context, inputCh chan<- string) {
    scanner := bufio.NewScanner(os.Stdin)
    for scanner.Scan() {
        line := strings.TrimSpace(scanner.Text())
        select {
        case inputCh <- line:
        case <-ctx.Done():
            return
        }
    }
}
```

---

## 7. 弹幕模块

### 7.1 弹幕队列没有背压控制

**问题描述**：
`danmaku.Send` 是同步调用的（等待窗口初始化完成后返回）。如果 AI 返回速度很快（比如截图间隔很短），而弹幕还没飘完，轨道池可能被耗尽。需要检查 `trackPool.acquire` 在轨道耗尽时的行为 — 如果它阻塞等待，会影响主循环；如果返回错误，弹幕会丢失。

**建议方案**：

如果当前轨道池已经满了，考虑：
- 将新弹幕放入一个有限容量的队列
- 如果队列也满了，丢弃最旧的待发送弹幕
- 记录 dropped 指标，用于后续调优

### 7.2 弹幕窗口泄漏风险

**问题描述**：
`bulletWindow.run` 方法在 `initErr` channel 返回后启动。如果 `run` 内部的 `WM_DESTROY` 处理没有被正确触发（比如程序异常退出），窗口资源可能泄漏。建议在程序关闭时遍历 `windowMap` 并主动销毁所有窗口。

**建议方案**：

添加 `CloseAll()` 函数：

```go
func CloseAll() {
    windowMap.Range(func(key, value interface{}) bool {
        hwnd := key.(win.HWND)
        win.DestroyWindow(hwnd)
        return true
    })
}
```

### 7.3 字体回退策略

**问题描述**：
`normalizeConfig` 中默认字体是 `"Microsoft YaHei UI"`。如果用户系统是英文版 Windows 或精简系统，这个字体可能不存在。当前没有字体检测和回退逻辑。

**建议方案**：

```go
var fallbackFonts = []string{
    "Microsoft YaHei UI",
    "SimHei",
    "Microsoft JhengHei",
    "Arial",
}

func resolveFont(cfg Config) string {
    if cfg.FontName != "" {
        return cfg.FontName
    }
    // 尝试 fallback 列表
    return fallbackFonts[0] // 简化示例
}
```

---

## 8. 日志与可观测性

### 8.1 缺少关键指标暴露

**问题描述**：
程序运行过程中，以下运行时指标无法感知：
- 每轮截图的耗时
- AI API 调用的延迟
- 弹幕发送的成功/失败计数
- 历史记录裁剪次数
- 截图文件占用的磁盘空间

**建议方案**：

增加轻量级指标收集（不需要引入 Prometheus，结构体 + 日志即可）：

```go
type Metrics struct {
    ScreenshotCount   int64
    ScreenshotErrors  int64
    AICallCount       int64
    AICallErrors      int64
    AICallLatencySum  time.Duration
    DanmakuSent       int64
    DanmakuErrors     int64
    HistoryTrims      int64
}
```

每 N 轮或程序退出时打印摘要。

### 8.2 日志文件无轮转和大小限制

**问题描述**：
日志按日期分目录写入，但没有文件大小限制。如果 `log_level: debug`，在截图频繁且 AI 返回内容多的情况下，单日日志可能膨胀到数百 MB。

**建议方案**：

使用 `lumberjack` 或类似工具进行日志轮转：

```go
import "gopkg.in/natefinch/lumberjack.v2"

logrus.SetOutput(&lumberjack.Logger{
    Filename:   filepath.Join(logDir, "ZhiMu.log"),
    MaxSize:    50,  // MB
    MaxBackups: 7,
    MaxAge:     30,  // 天
    Compress:   true,
})
```

或者直接用配置控制：

```yaml
log:
  max_size: 50    # 单文件最大 MB
  max_backups: 7  # 保留的旧文件数
  max_age: 30     # 旧文件保留天数
```

---

## 9. 依赖管理

### 9.1 部分依赖活跃度偏低

**问题描述**：

| 依赖 | 最后更新 | 备注 |
|---|---|---|
| `github.com/lxn/win` | 2021-02 | Windows API 绑定，较老但功能稳定 |
| `github.com/kbinani/screenshot` | 2025-06 | 活跃，卡在 v0.0.0 预发布版本 |
| `github.com/gordonklaus/portaudio` | 2025-02 | 活跃，但音频模块 WIP 中用不到 |
| `go.yaml.in/yaml/v2` | 旧版 | 可考虑迁移到 `gopkg.in/yaml.v3` |

**建议方案**：
- `lxn/win` 暂时不需要替换，功能完整
- `kbinani/screenshot` 保持关注，等稳定版发布后升级
- `portaudio` 如果音频模块短期内不会完成，可以从 `go.mod` 中先移除，需要时再加回
- `yaml/v2` → `yaml.v3` 迁移工作量小，v3 有更好的错误信息和节点路径功能

### 9.2 Go 版本声明偏高

**问题描述**：
`go.mod` 中 `go 1.25.0`。Go 1.25 刚刚稳定（2025 年 8 月左右），这会限制贡献者的 Go 版本。除非确实使用了 1.25 特有的特性，否则可以降低到 1.22 或 1.23 以扩大兼容范围。

**建议方案**：
检查是否使用了 1.25 特有特性（如 `range-over-func`、新的 `unique` 包等）。如果没有，将 `go.mod` 中的版本改为 `go 1.22.0`，`toolchain` 可选保留。

---

## 10. 文档与社区

### 10.1 缺少贡献指南

**建议**：在项目根目录添加 `CONTRIBUTING.md`，至少包含：
- 如何设置开发环境
- 代码风格要求
- 提交规范（如 Conventional Commits）
- 测试要求

### 10.2 英文 README 与中文文档不同步

**问题描述**：
`README.md`（英文）和 `docs/README-cn.md`（中文）内容大致相同但细节有差异。长期维护两套容易产生不一致。

**建议方案**：
选择一个作为"主文档"，另一个作为"精简版 + 链接"。例如 README.md 保留完整的英文内容，中文文档简化为：

```markdown
# ZhiMu（知幕）

中文简介 + 快速开始，详细文档请参阅 [README.md](../README.md)。
```

### 10.3 缺少 CHANGELOG

**建议**：添加 `CHANGELOG.md`，记录每个版本的变更。对于个人项目，保持简单的格式即可：

```markdown
# Changelog

## [0.2.0] - 2026-05-xx
### Added
- 多角色 AI 支持
- 历史记录裁剪

### Fixed
- 弹幕窗口无法销毁的问题

## [0.1.0] - 2026-04-xx
### Added
- 首个可用版本
```

---

## 改进优先级建议

按投入产出比和风险顺序排列：

| 优先级 | 改进项 | 预计工时 | 风险 |
|---|---|---|---|
| **P0 立即** | 2.1 AI 回复角色类型修复 | 0.5h | 低 |
| **P0 立即** | 5.3 enable 字段实际使用 | 0.5h | 低 |
| **P1 本周** | 1.1 Context 传递 + 优雅退出 | 2-3h | 中 |
| **P1 本周** | 2.4 请求超时 + 重试 | 1h | 低 |
| **P1 本周** | 5.1 API Key 环境变量支持 | 1h | 低 |
| **P2 本月** | 4.1 核心模块单元测试 | 3-4h | 低 |
| **P2 本月** | 3.1 错误处理分层统一 | 2h | 中 |
| **P2 本月** | 1.2 main.go 职责拆分 | 2h | 中 |
| **P3 下月** | 1.3 全局变量去重 | 3-4h | 高 |
| **P3 下月** | 2.3 独立角色会话 | 3h | 中 |
| **P4 远期** | 音频模块完成 | 未知 | 高 |
| **P4 远期** | Web 配置面板 | 未知 | 高 |

---

> **文档版本**：v1.0
> **最后更新**：2026-05-28
> **作者**：基于 DeepSeek TUI 代码审查生成
>
> 欢迎提交 Issue 或 PR 讨论本文档中的任何建议。
