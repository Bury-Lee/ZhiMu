package main

import (
	ai "ZhiMu/AI"
	"ZhiMu/core"
	"ZhiMu/danmaku"
	"ZhiMu/flags"
	"ZhiMu/screen_shot"
	"ZhiMu/utils"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/sirupsen/logrus"
)

func main() {
	args := flags.ParseFlag()
	core.Config = core.ReadConf(args.Setting)
	core.InitLogrus()
	core.InitAI()
	logrus.Debugf("配置:%+v", core.Config)
	ai.InitHistoryRecord()

	var msg string
	go func() {
		for {
			fmt.Scanln(&msg)
			if msg == "exit" {
				os.Exit(0)
			}
		}
	}()

	// Start the main service loop.
	for {
		time.Sleep(time.Duration(utils.RandomNum(core.Config.ScreenShot.MinInterval, core.Config.ScreenShot.MaxInterval)) * time.Second)
		// Capture a screenshot after a random interval and send it to the AI.
		imgFull, err := screen_shot.CaptureFullScreen()
		if err != nil {
			logrus.Errorf("截图失败:%v", err)
			continue
		}

		if core.Config.ScreenShot.CacheDir != "" {
			// Build the timestamp-based screenshot file name.
			timestamp := time.Now().Format("20060102_150405")
			filename := fmt.Sprintf("screenshot_%s.jpg", timestamp)
			filepath := filepath.Join(core.Config.ScreenShot.CacheDir, filename)

			screen_shot.SaveAsJPEG(imgFull, filepath, core.Config.ScreenShot.Quality)
		}
		logrus.Debugf("截图成功")
		b64data, err := screen_shot.ReturnBase64(imgFull, core.Config.ScreenShot.Quality)
		if err != nil {
			logrus.Errorf("截图编码失败:%v", err)
			continue
		}
		result, err := ai.SendToAIWithImage(msg, string(b64data))
		if err != nil {
			logrus.Errorf("ai失败:%v", err)
			continue
		}
		if msg != "" {
			msg = "" // Clear the terminal input after one request cycle.
		}
		var Conf_dm = danmaku.Config{
			FontSize: utils.RandomNum(20, 32),
			Speed:    float64(utils.RandomNum(180, 320)),
			Color:    danmaku.Color{R: byte(utils.RandomNum(0, 255)), G: byte(utils.RandomNum(0, 255)), B: byte(utils.RandomNum(0, 255))},
		}
		danmaku.Send(Conf_dm, result)
	}
}
