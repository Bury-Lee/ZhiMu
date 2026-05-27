package config

type AudioRecording struct {
	Enable   bool   `yaml:"enable"`    // Whether audio recording is enabled.
	CacheDir string `yaml:"cache_dir"` // Directory used to store audio cache files.
	Interval int    `yaml:"interval"`  // Recording interval in seconds.
}
