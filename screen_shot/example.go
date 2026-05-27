package screen_shot

func Example() {
	// Capture the full screen and save it.
	imgFull, err := CaptureFullScreen()
	if err != nil {
		panic(err)
	}
	if err := SaveAsJPEG(imgFull, "fullscreen.jpg", 85); err != nil {
		panic(err)
	}

	// Capture a specific area starting at (100,100) with size 800x600.
	imgArea, err := CaptureRect(100, 100, 800, 600)
	if err != nil {
		panic(err)
	}
	if err := SaveAsJPEG(imgArea, "area.jpg", 90); err != nil {
		panic(err)
	}
	b64data, err := ReturnBase64(imgArea, 85)
	if err != nil {
		panic(err)
	}
	// Print the Base64 encoded image string.
	println("Base64 encoded image data: " + string(b64data))
}
