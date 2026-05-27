package ai

import (
	"ZhiMu/config"
	"ZhiMu/core"
	"ZhiMu/utils"
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/sashabaranov/go-openai"
	"github.com/sirupsen/logrus"
)

// Prompt and message constants.

const (
	// Base system prompt template.
	SystemPromptTemplate = `你是%s，一个专业的直播互动AI助手。

## 你的角色定位
%s

## 直播场景规则
- 当前正在进行直播，你需要以%s的身份与观众互动
- 回复要自然、亲切，符合直播间的氛围
- 避免过于机械或官方的语气
- 回复长度控制在20-50字之间，简洁有力

## 特殊说明
当用户发送"当前正在直播"时，表示这是直播开始的初始化消息，请做好互动准备。`

	// Prompt used when only an image is provided.
	ImageOnlyPrompt = `请根据当前直播截图内容，生成一条简短、自然的弹幕回复。

要求：
1. 描述你对截图画面的真实感受或反应
2. 语气要像真实观众在发弹幕
3. 可以表达惊讶、赞赏、吐槽等情绪
4. 长度控制在15-30字
5. 不要使用"主播说"这类引导词`

	// Prefix added to streamer input.
	UserMessagePrefix = "主播说："
)

// HistoryManager stores plain-text conversation history in a thread-safe way.
type HistoryManager struct {
	mu           sync.Mutex
	messages     []openai.ChatCompletionMessage
	systemPrompt string // Fixed system prompt kept at messages[0].
}

var HistoryRecord *HistoryManager // Global conversation history manager.

// NewHistoryManager creates a new history manager.
func NewHistoryManager(systemPrompt string) *HistoryManager {
	return &HistoryManager{
		mu: sync.Mutex{},
		messages: []openai.ChatCompletionMessage{
			{
				Role:    openai.ChatMessageRoleSystem,
				Content: systemPrompt,
			},
		},
		systemPrompt: systemPrompt,
	}
}

// Len returns the current history length.
func (hm *HistoryManager) Len() int {
	hm.mu.Lock()
	defer hm.mu.Unlock()
	return len(hm.messages)
}

// TrimHistory trims history while preserving complete recent rounds.
func (hm *HistoryManager) TrimHistory() {
	hm.mu.Lock()
	defer hm.mu.Unlock()

	// Skip trimming when the limit has not been reached.
	if len(hm.messages) <= core.Config.HistoryConfig.MaxHistoryLength {
		return
	}

	newMessages := make([]openai.ChatCompletionMessage, 0, core.Config.HistoryConfig.MaxHistoryLength)

	// Always keep the system prompt at the beginning.
	newMessages = append(newMessages, openai.ChatCompletionMessage{
		Role:    openai.ChatMessageRoleSystem,
		Content: hm.systemPrompt,
	})

	// Keep history from the configured cut position and preserve full rounds.
	start := core.Config.HistoryConfig.CutStartPosition
	if start%2 == 0 {
		start++ // Ensure trimming starts from a user message.
	}

	if start < len(hm.messages) {
		newMessages = append(newMessages, hm.messages[start:]...)
	}

	hm.messages = newMessages
	logrus.Debugf("历史已裁剪，当前长度: %d", len(hm.messages))
}

// AddMessage appends a message to history.
func (hm *HistoryManager) AddMessage(msg openai.ChatCompletionMessage) {
	hm.mu.Lock()
	defer hm.mu.Unlock()
	hm.messages = append(hm.messages, msg)
}

// GetMessages returns a copy of the history messages.
func (hm *HistoryManager) GetMessages() []openai.ChatCompletionMessage {
	hm.mu.Lock()
	defer hm.mu.Unlock()
	messages := make([]openai.ChatCompletionMessage, len(hm.messages))
	copy(messages, hm.messages)
	return messages
}

// buildSystemPrompt builds the full system prompt.
func buildSystemPrompt(conf config.AI) string {
	return fmt.Sprintf(SystemPromptTemplate, conf.Name, conf.Prompt, conf.Name)
}

// buildUserContent builds the user-visible message payload.
func buildUserContent(msg string, hasImage bool) string {
	msg = strings.TrimSpace(msg)

	// Image-only mode.
	if msg == "" && hasImage {
		return ImageOnlyPrompt
	}

	// Text-only mode.
	if msg != "" && !hasImage {
		return UserMessagePrefix + msg
	}

	// Mixed text and image mode.
	if msg != "" && hasImage {
		return UserMessagePrefix + msg + "（附截图如下）"
	}

	return ""
}

// sendToAI sends a request to the AI model.
func sendToAI(client *openai.Client, conf config.AI, msg, image string) (string, error) {
	if client == nil {
		return "", fmt.Errorf("AI client未初始化")
	}

	// Build the outgoing user payload.
	hasImage := image != ""
	userContent := buildUserContent(msg, hasImage)

	// Build the system prompt.
	systemPrompt := buildSystemPrompt(conf)

	// Load history messages.
	historyMessages := HistoryRecord.GetMessages()

	// Build the final message list.
	messages := make([]openai.ChatCompletionMessage, 0, len(historyMessages)+2)

	// Append history first.
	messages = append(messages, historyMessages...)

	// Append the current system prompt when it differs from history.
	if systemPrompt != HistoryRecord.systemPrompt {
		messages = append(messages, openai.ChatCompletionMessage{
			Role:    openai.ChatMessageRoleSystem,
			Content: systemPrompt,
		})
	}

	// Build the current user message.
	var userMsg openai.ChatCompletionMessage
	if hasImage {
		userMsg = openai.ChatCompletionMessage{
			Role: openai.ChatMessageRoleUser,
			MultiContent: []openai.ChatMessagePart{
				{
					Type: openai.ChatMessagePartTypeText,
					Text: userContent,
				},
				{
					Type: openai.ChatMessagePartTypeImageURL,
					ImageURL: &openai.ChatMessageImageURL{
						URL: "data:image/jpeg;base64," + image,
					},
				},
			},
		}
	} else {
		userMsg = openai.ChatCompletionMessage{
			Role:    openai.ChatMessageRoleUser,
			Content: userContent,
		}
	}

	messages = append(messages, userMsg)

	// Log request details for debugging.
	logrus.Debugf("发送AI请求，消息数量: %d, 模型: %s", len(messages), conf.Model)

	// Call the API.
	logrus.Debugf("%+v", messages)
	resp, err := client.CreateChatCompletion(
		context.Background(),
		openai.ChatCompletionRequest{
			Model:       conf.Model,
			Messages:    messages,
			Temperature: conf.Temperature, // Increase response diversity.
			MaxTokens:   conf.MaxTokens,   // Limit response length.
		},
	)

	if err != nil {
		return "", fmt.Errorf("AI请求失败: %w", err)
	}

	if len(resp.Choices) == 0 {
		return "", fmt.Errorf("AI未返回有效回复")
	}

	assistantContent := strings.TrimSpace(resp.Choices[0].Message.Content)

	// Validate the assistant response.
	if assistantContent == "" {
		return "", fmt.Errorf("AI返回空回复")
	}

	return assistantContent, nil
}

// SendToAIWithImage sends a message with an optional image and updates history.
func SendToAIWithImage(msg, image string) (string, error) {
	// Validate AI configuration before sending.
	if len(core.AIClient) == 0 || len(core.Config.AI) == 0 {
		return "", fmt.Errorf("AI服务未配置")
	}

	// Pick an AI model at random.
	index := utils.RandomNum(0, len(core.AIClient)-1)
	client := core.AIClient[index]
	conf := core.Config.AI[index]

	// Send the request.
	assistantContent, err := sendToAI(client, conf, msg, image)
	if err != nil {
		logrus.Errorf("AI请求失败 (模型:%s): %v", conf.Name, err)
		return "", err
	}

	// Add the user-side record into history.
	userContent := msg
	if userContent == "" {
		userContent = "主播本轮未发言"
	}

	HistoryRecord.AddMessage(openai.ChatCompletionMessage{
		Role:    openai.ChatMessageRoleUser,
		Content: userContent,
	})

	HistoryRecord.AddMessage(openai.ChatCompletionMessage{
		Role:    openai.ChatMessageRoleUser,
		Content: "观众" + conf.Name + "说" + assistantContent,
	})

	// Keep the history window within limits.
	if HistoryRecord.Len() > core.Config.HistoryConfig.MaxHistoryLength {
		HistoryRecord.TrimHistory()
	}

	logrus.Infof("AI回复成功 (模型:%s): %s", conf.Name, assistantContent)
	return assistantContent, nil
}

// InitHistoryRecord initializes the global history manager.
func InitHistoryRecord() {
	// Use an explicit default system prompt.
	systemPrompt := `你是一个专业的直播AI助手。当前正在进行直播，你需要：
1. 保持亲切、自然的互动语气
2. 回复要简洁有力，符合弹幕风格
3. 积极参与直播间话题讨论
4. 避免过于冗长或官方的表述`

	HistoryRecord = NewHistoryManager(systemPrompt)
	logrus.Info("AI历史记录器初始化完成")
}

// ClearHistory resets the conversation history.
func ClearHistory() {
	InitHistoryRecord()
	logrus.Info("AI历史记录已清空")
}

// GetHistoryLength returns the current history size for debugging.
func GetHistoryLength() int {
	if HistoryRecord == nil {
		return 0
	}
	return HistoryRecord.Len()
}
