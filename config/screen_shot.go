package config

type ScreenShot struct {
	Enable      bool   `yaml:"enable"`       // Whether screen capture is enabled.
	MinInterval int    `yaml:"min_interval"` // Minimum capture interval in seconds.
	MaxInterval int    `yaml:"max_interval"` // Maximum capture interval in seconds.
	Format      string `yaml:"format"`       // Screenshot format.
	CacheDir    string `yaml:"cache_dir"`    // Cache directory for saved screenshots.
	Quality     int    `yaml:"quality"`      // Screenshot compression quality.
}
