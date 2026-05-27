package core

import (
	"ZhiMu/config"

	"github.com/sashabaranov/go-openai"
	"github.com/sirupsen/logrus"
)

func InitAIClient(config *config.AI) *openai.Client {
	conf := openai.DefaultConfig(config.ApiKey)
	conf.BaseURL = config.Host
	conf.APIType = openai.APIType(config.APIType)

	client := openai.NewClientWithConfig(conf)
	logrus.Info("模型已加载: " + config.Model)
	// TODO: Add model connectivity verification during initialization.

	if client == nil {
		logrus.Panic("ai连接失败!")
	}
	return client
}

func InitAI() {
	AIClient = make([]*openai.Client, 0, len(Config.AI))
	for _, config := range Config.AI {
		AIClient = append(AIClient, InitAIClient(&config))
	}
}
