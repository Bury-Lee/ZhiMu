# ZhiMu

Other Language: [中文](docs/README-cn.md)

ZhiMu is an AI-powered danmaku assistant for live streaming on Windows. It periodically captures the current screen, sends the screenshot together with optional streamer input to an LLM, and renders the generated short comments as floating danmaku on top of the desktop.

The current core pipeline is:

`screen capture -> AI analysis -> danmaku generation -> floating overlay display`

## Features

- Random interval screen capture for lightweight live-scene perception
- Image-only and image-plus-text prompting
- Multiple AI personas for different audience styles
- Conversation history window to reduce context breaks
- Windows top-level transparent danmaku overlay without stealing focus
- File logging for debugging and troubleshooting
- Reserved audio recording module that is still under development

## Use Cases

- Companion danmaku for game streams
- Local demos or stream effect enhancement
- Rapid prototyping for AI interaction ideas
- Multi-persona audience simulation

## Project Structure

```text
ZhiMu
├─ AI/               AI requests, prompts, and history management
├─ audio_recording/  Audio recording related code (in progress)
├─ config/           Configuration struct definitions
├─ core/             Config loading, logging, AI initialization
├─ danmaku/          Windows transparent danmaku overlay
├─ docs/             Additional documentation
├─ flags/            CLI arguments and embedded sample config
├─ screen_shot/      Screen capture and encoding helpers
├─ utils/            Shared utility functions
├─ main.go           Program entry
└─ settings.yaml     Example runtime configuration
```

## Requirements

- Operating system: Windows
- Go: `1.25` or later
- AI service: OpenAI Chat Completions compatible API
- Display environment: desktop screen capture available

Notes:

- The `danmaku` module currently depends on Windows APIs.
- The default sample `host` values point to local or LAN model services. Update them for your environment.

## Quick Start

### 1. Clone the project

```bash
git clone https://github.com/Bury-Lee/ZhiMu?tab=readme-ov-file
cd ZhiMu
```

### 2. Generate a sample config

```bash
go run . -initSetting
```

To write the sample config to another path:

```bash
go run . -initSetting -setting custom-settings.yaml
```

### 3. Update the config

At minimum, check these fields:

- `ai[].host`
- `ai[].apiKey`
- `ai[].model`
- `ai[].prompt`
- `screen_shot.cache_dir`
- `log.dir`

### 4. Test AI connectivity

```bash
go run . -connectTest
```

### 5. Start the program

```bash
go run .
```

After startup, the program:

1. Loads `settings.yaml`
2. Initializes logging and AI clients
3. Captures the screen at random intervals
4. Sends content to the AI model
5. Displays scrolling danmaku at the top of the screen

## CLI Flags

| Flag | Description |
| --- | --- |
| `-initSetting` / `-i` | Generate a sample configuration file |
| `-setting` / `-s` | Specify a configuration file path |
| `-connectTest` / `-c` | Test AI model connectivity |

Notes:

- You can type extra text into the terminal while the program is running. That text is sent to the AI together with the current screenshot.
- Type `exit` in the terminal to stop the program.

## Configuration Overview

### `run_mode`

- `develop`: includes caller information in logs
- `release`: keeps logs more compact

### `log`

| Field | Description |
| --- | --- |
| `app` | Log file name |
| `dir` | Log directory |
| `log_level` | Minimum log level such as `debug`, `info`, `warn`, `error` |

### `ai`

Each AI entry represents one audience persona:

| Field | Description |
| --- | --- |
| `enable` | Whether the persona is enabled |
| `name` | Persona name |
| `prompt` | Persona prompt |
| `model` | Model name |
| `temperature` | Generation temperature |
| `max_tokens` | Maximum output length |
| `host` | Model endpoint |
| `apiKey` | API key |
| `apiType` | API type, for example `openai` |

### `screen_shot`

| Field | Description |
| --- | --- |
| `enable` | Whether screen capture is enabled |
| `min_interval` | Minimum capture interval in seconds |
| `max_interval` | Maximum capture interval in seconds |
| `format` | Screenshot format |
| `cache_dir` | Screenshot cache directory, empty disables saving |
| `quality` | JPEG quality from `1-100` |

### `history_config`

| Field | Description |
| --- | --- |
| `max_length` | Maximum history window size |
| `start_position` | Start position kept after history trimming |

### `audio_recording`

The audio recording module is reserved but not yet connected to the main flow:

```yaml
audio_recording:
  enable: false
```

## Example Config

```yaml
run_mode: develop

log:
  app: ZhiMu
  dir: logs
  log_level: debug

ai:
  - enable: true
    name: XiaoZhi
    prompt: "You are XiaoZhi, a technical audience member in the stream."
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

## Limitations

- Screen capture currently targets the primary display
- Danmaku rendering depends on Windows APIs
- Audio and speech-related capabilities are still under development
- Output quality depends heavily on the prompt and model quality
- Very high capture frequency may introduce extra performance cost

## Roadmap Ideas

- Multi-monitor capture strategies
- Speech recognition and live audio understanding
- Danmaku deduplication, throttling, and persona weighting
- Web configuration panel or system tray support

## Documentation

- Chinese documentation: [`docs/README-cn.md`](docs/README-cn.md)

## License

This project is licensed under the Apache 2.0 License. See `LICENSE` for details.
