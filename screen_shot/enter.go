package screen_shot

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/jpeg"
	"os"

	"github.com/kbinani/screenshot"
)

// CaptureFullScreen captures the primary display and returns an RGBA image.
func CaptureFullScreen() (*image.RGBA, error) {
	bounds := screenshot.GetDisplayBounds(0)
	return screenshot.CaptureRect(bounds)
}

// CaptureRect captures a specific rectangle area.
func CaptureRect(x, y, width, height int) (*image.RGBA, error) {
	rect := image.Rect(x, y, x+width, y+height)
	return screenshot.CaptureRect(rect)
}

// SaveAsJPEG saves an image as a JPEG file.
func SaveAsJPEG(img image.Image, filename string, quality int) error {
	f, err := os.Create(filename)
	if err != nil {
		return err
	}
	defer f.Close()

	opts := &jpeg.Options{Quality: quality}
	return jpeg.Encode(f, img, opts)
}

// ReturnBase64 encodes an image as JPEG and then converts it to Base64 bytes.
func ReturnBase64(img image.Image, quality int) ([]byte, error) {
	var buf bytes.Buffer
	opts := &jpeg.Options{Quality: quality}
	err := jpeg.Encode(&buf, img, opts)
	if err != nil {
		return nil, err
	}

	// Encode the JPEG bytes as Base64 output.
	b64 := make([]byte, base64.StdEncoding.EncodedLen(buf.Len()))
	base64.StdEncoding.Encode(b64, buf.Bytes())
	return b64, nil
}
