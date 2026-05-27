package config

type Config struct {
	RunMode        string         `yaml:"run_mode"`        // Runtime mode: develop or release.
	Log            Log            `yaml:"log"`             // Logging configuration.
	AI             []AI           `yaml:"ai"`              // AI persona configuration list.
	ScreenShot     ScreenShot     `yaml:"screen_shot"`     // Screen capture configuration.
	AudioRecording AudioRecording `yaml:"audio_recording"` // Audio recording configuration.
	HistoryConfig  HistoryConfig  `yaml:"history_config"`
}
