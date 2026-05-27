package audio_recording

// Config defines the audio recording options.
type Config struct {
	Channel          int    // Buffer count, default is 1.
	Source           int    // Audio source type: speaker, microphone, or mixed.
	SpeakerDevice    string // Speaker device name, empty uses the default device.
	MicrophoneDevice string // Microphone device name, empty uses the default device.
	FFmpegPath       string // Path to ffmpeg, empty uses "ffmpeg".
	SampleRate       int    // Sample rate in Hz, default is 44100.
	Channels         int    // Channel count, default is 2 for stereo.
}
