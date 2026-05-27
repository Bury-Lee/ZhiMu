package audio_recording

import (
	"encoding/binary"
	"fmt"
	"os"
	"time"

	"github.com/gordonklaus/portaudio"
)

func Example2() {
	// Initialize PortAudio.
	if err := portaudio.Initialize(); err != nil {
		panic(err)
	}
	defer portaudio.Terminate()

	// Create the WAV output file.
	outputFile, err := os.Create("recording.wav")
	if err != nil {
		panic(err)
	}
	defer outputFile.Close()

	// Recording parameters.
	sampleRate := 44100
	framesPerBuffer := 1024
	recordDuration := 5 * time.Second // Record for 5 seconds.

	// Create the audio buffer.
	buffer := make([]int16, framesPerBuffer)

	// Open the default input stream.
	stream, err := portaudio.OpenDefaultStream(
		1,                   // Input channel count.
		0,                   // Output channel count, 0 means record only.
		float64(sampleRate), // Sample rate.
		framesPerBuffer,     // Frames per callback.
		buffer,              // Audio buffer.
	)
	if err != nil {
		panic(fmt.Errorf("打开音频流失败: %w", err))
	}
	defer stream.Close()

	// Write the WAV header.
	writeWAVHeader(outputFile, sampleRate, 1, 16)

	// Start recording.
	if err := stream.Start(); err != nil {
		panic(err)
	}
	defer stream.Stop()

	fmt.Println("开始录音...")

	// Record for the configured duration.
	startTime := time.Now()
	for time.Since(startTime) < recordDuration {
		// Read audio frames.
		if err := stream.Read(); err != nil {
			panic(err)
		}

		// Append frames to the file.
		if err := binary.Write(outputFile, binary.LittleEndian, buffer); err != nil {
			panic(err)
		}
	}

	// Update size fields in the WAV header.
	updateWAVHeader(outputFile)

	fmt.Println("录音完成！文件保存为 recording.wav")
}

// writeWAVHeader writes a WAV file header.
func writeWAVHeader(file *os.File, sampleRate, numChannels, bitsPerSample int) {
	// Write placeholder sizes and patch them after recording.
	header := make([]byte, 44)
	copy(header[0:4], "RIFF")
	copy(header[8:12], "WAVE")
	copy(header[12:16], "fmt ")
	binary.LittleEndian.PutUint32(header[16:20], 16) // fmt chunk size
	binary.LittleEndian.PutUint16(header[20:22], 1)  // PCM format
	binary.LittleEndian.PutUint16(header[22:24], uint16(numChannels))
	binary.LittleEndian.PutUint32(header[24:28], uint32(sampleRate))
	byteRate := sampleRate * numChannels * bitsPerSample / 8
	binary.LittleEndian.PutUint32(header[28:32], uint32(byteRate))
	binary.LittleEndian.PutUint16(header[32:34], uint16(numChannels*bitsPerSample/8))
	binary.LittleEndian.PutUint16(header[34:36], uint16(bitsPerSample))
	copy(header[36:40], "data")

	file.Write(header)
}

func updateWAVHeader(file *os.File) {
	file.Seek(0, 2) // Move to the end of the file.
	fileSize, _ := file.Seek(0, 1)

	// Update the RIFF chunk size.
	file.Seek(4, 0)
	binary.Write(file, binary.LittleEndian, uint32(fileSize-8))

	// Update the data chunk size.
	file.Seek(40, 0)
	binary.Write(file, binary.LittleEndian, uint32(fileSize-44))
}
