package config

type HistoryConfig struct {
	MaxHistoryLength int `yaml:"max_length"`
	CutStartPosition int `yaml:"start_position"`
}
