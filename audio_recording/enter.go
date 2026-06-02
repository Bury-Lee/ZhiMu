package audio_recording

import (
	"ZhiMu/core"
	"encoding/json"
	"io"
	"log"
	"net/http"

	"github.com/sirupsen/logrus"
)

type Message struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

type Response struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

// 处理消息的 handler
func handleMessage(w http.ResponseWriter, r *http.Request) {
	// 只接受 POST 请求
	if r.Method != http.MethodPost {
		http.Error(w, "只支持 POST", http.StatusMethodNotAllowed)
		return
	}

	// 读取 body
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "读取失败", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	// 解析 JSON
	var msg Message
	if err := json.Unmarshal(body, &msg); err != nil {
		http.Error(w, "JSON 格式错误", http.StatusBadRequest)
		return
	}

	// 处理消息
	log.Printf("[收到消息] %s: %s", msg.Name, msg.Content)

	// 返回响应
	resp := Response{Status: "ok", Message: "收到消息"}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(resp)
}

// 健康检查接口（可选）
func healthCheck(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("ok"))
}

func InitAudioRecording() {
	// 注册路由
	if !core.Config.AudioRecording.Enable {
		return
	}
	http.HandleFunc("/send", handleMessage)
	http.HandleFunc("/health", healthCheck)

	logrus.Infof("录音已启动")
	log.Fatal(http.ListenAndServe("127.0.0.1:6878", nil))
}
