# ZhiMu

知幕（ZhiMu）是一个面向直播场景的 AI 弹幕助手。程序会定时截取当前屏幕画面，将截图与可选的主播输入一起发送给大模型，再把生成的短句以 Windows 浮窗弹幕的形式滚动展示出来。

英文文档请见根目录 `README.md`。

当前版本的核心链路是：

`屏幕截图 -> AI 分析 -> 弹幕生成 -> 屏幕滚动展示`

## 项目特性

- 定时随机截图，模拟直播间实时感知
- 支持图文混合输入，也支持纯截图模式
- 支持配置多个 AI 角色，生成不同风格的观众弹幕
- 内置历史上下文窗口，避免回复完全割裂
- 弹幕使用 Windows 顶层透明窗口展示，不抢焦点
- 支持日志落盘，便于调试与排查问题
- 预留音频录制模块，当前仍处于开发中

## 适用场景

- 游戏直播陪伴弹幕
- 本地演示或直播效果增强
- AI 互动玩法原型验证
- 多人格观众模拟

## 架构概览

```mermaid
flowchart LR
    A[main.go 主循环] --> B[flags 解析参数]
    A --> C[core 读取配置与初始化日志]
    A --> D[screen_shot 屏幕截图]
    A --> E[AI 图文分析与弹幕生成]
    A --> F[danmaku Windows 浮窗弹幕]

    C --> C1[settings.yaml]
    C --> C2[logrus]
    E --> E1[OpenAI 兼容接口]
    E --> E2[HistoryManager 上下文窗口]
    F --> F1[user32 layered window]
```

## 运行流程

```mermaid
sequenceDiagram
    participant User as 主播输入
    participant Main as 主程序
    participant Shot as 截图模块
    participant AI as AI 模块
    participant DM as 弹幕模块

    Main->>Main: 读取配置并初始化
    loop 随机间隔触发
        User-->>Main: 可选命令行输入
        Main->>Shot: 截取主屏幕
        Shot-->>Main: 返回图片
        Main->>AI: 发送文本和截图
        AI-->>Main: 返回弹幕文本
        Main->>DM: 创建浮窗弹幕
        DM-->>User: 屏幕顶部滚动显示
    end
```

## 目录结构

```text
ZhiMu
├─ AI/               AI 请求、提示词、历史上下文
├─ audio_recording/  音频录制相关代码（开发中）
├─ config/           配置结构体定义
├─ core/             配置读取、日志、AI 初始化
├─ danmaku/          Windows 透明弹幕窗口
├─ docs/             补充文档
├─ flags/            命令行参数与示例配置
├─ screen_shot/      屏幕截图与编码
├─ utils/            通用工具函数
├─ main.go           程序入口
└─ settings.yaml     运行配置示例
```

## 环境要求

- 操作系统：Windows
- Go：`1.25` 或更高版本
- AI 服务：兼容 OpenAI Chat Completions 接口
- 显示环境：支持桌面截图

说明：

- `danmaku` 模块使用了 Windows 专用实现，非 Windows 平台无法正常展示弹幕。
- 默认配置里的 `host` 指向局域网模型服务，请按你的实际环境修改。

## 快速开始

### 1. 克隆项目

```bash
git clone https://github.com/Bury-Lee/ZhiMu?tab=readme-ov-file
cd ZhiMu
```

### 2. 初始化配置

程序支持生成一份示例配置文件：

```bash
go run . -initSetting
```

如果你想指定配置文件路径：

```bash
go run . -initSetting -setting custom-settings.yaml
```

### 3. 修改配置

至少确认以下配置项：

- `ai[].host`：模型服务地址
- `ai[].apiKey`：模型密钥
- `ai[].model`：模型名称
- `ai[].prompt`：角色提示词
- `screen_shot.cache_dir`：截图缓存目录
- `log.dir`：日志输出目录

### 4. 连通性测试

```bash
go run . -connectTest
```

### 5. 启动程序

```bash
go run .
```

启动后程序会：

1. 读取 `settings.yaml`
2. 初始化日志和 AI 客户端
3. 随机间隔执行截图
4. 调用 AI 生成弹幕
5. 在屏幕上方显示滚动弹幕

## 命令行参数

| 参数 | 说明 |
| --- | --- |
| `-initSetting` / `-i` | 生成示例配置文件 |
| `-setting` / `-s` | 指定配置文件路径 |
| `-connectTest` / `-c` | 测试 AI 模型连通性 |

说明：

- 程序运行过程中可在命令行输入一段文本，内容会作为本轮额外上下文一并发给 AI。
- 输入 `exit` 可直接退出程序。

## 配置说明

### `run_mode`

- `develop`：开发模式，日志会带调用位置
- `release`：发布模式，日志更简洁

### `log`

| 字段 | 说明 |
| --- | --- |
| `app` | 日志文件名 |
| `dir` | 日志目录 |
| `log_level` | 最低日志级别，如 `debug`、`info` |

### `ai`

每个 AI 节点代表一个“观众角色”：

| 字段 | 说明 |
| --- | --- |
| `enable` | 是否启用该角色 |
| `name` | 角色名称 |
| `prompt` | 人格提示词 |
| `model` | 模型名 |
| `temperature` | 生成温度 |
| `max_tokens` | 最大输出长度 |
| `host` | 模型接口地址 |
| `apiKey` | 访问密钥 |
| `apiType` | 接口类型，当前示例为 `openai` |

### `screen_shot`

| 字段 | 说明 |
| --- | --- |
| `enable` | 是否启用截图 |
| `min_interval` | 最小截图间隔，单位秒 |
| `max_interval` | 最大截图间隔，单位秒 |
| `format` | 截图格式，当前主流程以 JPEG 编码发送 |
| `cache_dir` | 截图缓存目录，留空则不落盘 |
| `quality` | JPEG 质量，范围 `1-100` |

### `history_config`

| 字段 | 说明 |
| --- | --- |
| `max_length` | 历史窗口最大长度 |
| `start_position` | 裁剪历史时的起始保留位置 |

### `audio_recording`

音频录制模块已预留配置，但主流程暂未接入，当前建议保持关闭：

```yaml
audio_recording:
  enable: false
```

## 示例配置片段

```yaml
run_mode: develop

log:
  app: ZhiMu
  dir: logs
  log_level: debug

ai:
  - enable: true
    name: 小知
    prompt: "你是直播间观众小知，偏技术分析风格。"
    model: qwen/qwen3.5-9b
    temperature: 0.7
    max_tokens: 150
    host: http://127.0.0.1:1234/v1
    apiKey: "your-api-key"
    apiType: openai

screen_shot:
  enable: true
  min_interval: 1
  max_interval: 3
  format: jpg
  cache_dir: cache
  quality: 85

history_config:
  max_length: 20
  start_position: 5
```

## 日志与输出

- 终端日志使用彩色输出，便于区分级别
- 文件日志按日期分目录写入到 `log.dir`
- 开发模式下会记录调用文件和函数位置

## 当前限制

- 当前截图逻辑默认截取主显示器
- 弹幕展示依赖 Windows API
- 音频录制与语音相关能力仍在开发中
- AI 回复质量高度依赖提示词与模型能力
- 若截图频率过高，可能带来额外性能开销

## 后续扩展方向

- 支持多显示器截图策略
- 接入语音识别与直播音频理解
- 增加弹幕去重、节流与角色权重
- 支持 Web 配置面板或系统托盘

## 许可证

本项目使用 Apache 2.0 许可证，详见 `LICENSE`。
