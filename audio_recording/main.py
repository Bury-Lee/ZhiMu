from Lib.A2T import A2TConfig, A2TTask, check_network
import requests
"""
主函数：演示如何使用 A2TTask 类
启动实时语音识别并打印识别结果
"""
# 创建配置对象（使用默认配置）
config = A2TConfig()

# 检查网络状态（首次运行会下载模型）
check_network()

print("正在初始化 Whisper 模型，请稍候...")

# 自定义识别结果回调函数
def custom_print(payload):
    """
    自定义回调函数
    """
    print(f"[实时录音探测] {payload['text']}")
    resp = requests.post("http://localhost:6878/send", 
                        json={"name": "record", "content":payload})
    print(f"发送数据:{resp.json()}")
    # 如果需要查看完整 JSON 数据，可以取消下面的注释
    # print(json.dumps(payload, ensure_ascii=False))

# 创建 A2T 任务实例
task = A2TTask(config=config, on_text=custom_print)

# 打印使用说明
print("A2T 任务已启动，开始麦克风实时转写。")
print("提示: 说话后停顿约 1 秒会自动提交识别结果。")
print("按 Ctrl+C 可结束任务。")

try:
    # 启动任务
    task.start()
    # 等待用户中断
    task.wait()
finally:
    # 确保资源被正确释放
    task.stop()
