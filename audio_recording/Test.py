import requests
import time
import random

def send_message(name, content):
    resp = requests.post("http://localhost:6878/send", 
                        json={"name": name, "content": content})
    print(resp.json())

# 时不时发送消息
while True:
    time.sleep(1)  # 随机等2-5秒
    send_message("python_client", f"Hello at {time.time()}")

