package core

import (
	"ZhiMu/config"

	"github.com/sashabaranov/go-openai"
)

var Config *config.Config
var AIClient []*openai.Client
