import os
import queue
import threading
import json
import time
import traceback
import urllib.request
from dataclasses import dataclass
from typing import Callable, Optional

import numpy as np
import pyaudio

# 必须在导入 faster_whisper 之前设置，改变模型下载源为镜像站
os.environ["HF_ENDPOINT"] = "https://hf-mirror.com"

from faster_whisper import WhisperModel


@dataclass
class A2TConfig:
    """
    音频转文字配置类
    用于配置语音识别的各项参数
    """
    
    # ===== 模型配置 =====
    model_size: str = "base"           # Whisper 模型大小：tiny/base/small/medium/large
    device: str = "cpu"                # 推理设备：cpu 或 cuda
    compute_type: str = "int8"         # 量化类型：int8/int16/float16/float32
    
    # ===== 音频采集配置 =====
    sample_rate: int = 16000           # 采样率（Hz），Whisper 推荐使用 16kHz
    channels: int = 1                  # 声道数：1=单声道，2=立体声
    chunk_ms: int = 100                # 每次从麦克风读取的音频块时长（毫秒）
    
    # ===== 语音活动检测（VAD）配置 =====
    min_speech_seconds: float = 0.8    # 最短有效语音时长（秒），低于此值的音频将被忽略
    silence_seconds: float = 0.9       # 静音多久后切分语音段（秒），用于判断一句话的结束
    max_segment_seconds: float = 12.0  # 单个语音片段的最大时长（秒），避免过长音频导致延迟
    
    volume_threshold: float = 0.015    # 音量阈值（0-1），低于此值视为静音，值越小越敏感
    
    # ===== 识别配置 =====
    language: str = "zh"               # 识别语言：zh(中文)/en(英文)/ja(日文)等
    word_timestamps: bool = False      # 是否输出每个词的时间戳
    vad_filter: bool = True            # 是否启用 VAD 过滤（去除静音部分）

    @property
    def frames_per_buffer(self) -> int:
        """
        计算每次回调所需的音频帧数
        返回: 每次读取的样本点数量
        """
        return int(self.sample_rate * self.chunk_ms / 1000)


class A2TTask:
    """
    实时音频转文字任务类
    管理麦克风录音和语音识别的完整流程
    """
    
    def __init__(
        self,
        config: Optional[A2TConfig] = None,
        on_text: Optional[Callable[[dict], None]] = None,
    ) -> None:
        """
        初始化 A2T 任务
        
        参数:
            config: 配置对象，为 None 时使用默认配置
            on_text: 识别结果回调函数，接收一个 dict 参数
        """
        # 使用提供的配置或默认配置
        self.config = config or A2TConfig()
        
        # 设置回调函数，未提供时使用默认打印函数
        self.on_text = on_text or self._default_on_text
        
        # 初始化 Whisper 模型
        # WhisperModel 会自动下载模型文件（首次运行）
        self.model = WhisperModel(
            self.config.model_size,
            device=self.config.device,
            compute_type=self.config.compute_type,
        )
        
        # 初始化 PyAudio 对象（音频 I/O）
        self.audio = pyaudio.PyAudio()
        
        # 线程安全的音频数据队列，用于在录音回调和工作线程间传递数据
        self.audio_queue: "queue.Queue[bytes]" = queue.Queue()
        
        # 停止事件，用于通知所有线程停止工作
        self.stop_event = threading.Event()
        
        # 音频流对象
        self.stream = None
        
        # 工作线程（处理音频识别）
        self.worker_thread: Optional[threading.Thread] = None
        
        # 片段计数器，用于给每个识别结果编号
        self.segment_index = 0
        
        # 关闭标志
        self.closed = False

    def start(self) -> None:
        """
        启动录音和识别任务
        打开麦克风并启动后台处理线程
        """
        # 防止重复启动
        if self.stream is not None:
            return

        # 清除停止标志
        self.stop_event.clear()
        
        # 打开音频输入流，设置回调函数
        self.stream = self.audio.open(
            format=pyaudio.paInt16,                     # 16位整数格式
            channels=self.config.channels,               # 声道数
            rate=self.config.sample_rate,                # 采样率
            input=True,                                  # 输入模式（录音）
            frames_per_buffer=self.config.frames_per_buffer,  # 每次回调的帧数
            stream_callback=self._audio_callback,        # 数据回调函数
        )
        
        # 启动音频流
        self.stream.start_stream()

        # 创建并启动后台工作线程
        self.worker_thread = threading.Thread(
            target=self._process_audio,
            name="a2t-worker",
            daemon=True,          # 设为守护线程，主线程退出时自动结束
        )
        self.worker_thread.start()

    def stop(self) -> None:
        """
        停止任务并释放所有资源
        关闭音频流、等待线程结束、释放 PyAudio 资源
        """
        # 发送停止信号
        self.stop_event.set()

        # 关闭音频流
        if self.stream is not None:
            try:
                self.stream.stop_stream()      # 停止数据流
            finally:
                self.stream.close()            # 关闭流对象
                self.stream = None

        # 等待工作线程结束（最多等待2秒）
        if self.worker_thread and self.worker_thread.is_alive():
            self.worker_thread.join(timeout=2)

        # 终止 PyAudio 实例（仅执行一次）
        if not self.closed:
            self.audio.terminate()
            self.closed = True

    def wait(self) -> None:
        """
        阻塞主线程，直到收到停止信号
        通常用于等待用户按下 Ctrl+C
        """
        try:
            # 循环检查停止标志
            while not self.stop_event.is_set():
                time.sleep(0.2)      # 避免空转占用 CPU
        except KeyboardInterrupt:
            # 用户按下 Ctrl+C 时的清理工作
            print("\n收到中断，正在停止 A2T 任务...")
            self.stop()

    def _audio_callback(self, in_data, frame_count, time_info, status):
        """
        PyAudio 音频数据回调函数
        当麦克风采集到新数据时被调用，将数据放入队列供工作线程处理
        
        参数:
            in_data: 原始音频数据（bytes 格式）
            frame_count: 帧数
            time_info: 时间信息
            status: 状态标志
            
        返回:
            (None, pyaudio.paContinue) 表示继续录音
        """
        # 忽略不需要的参数
        del frame_count, time_info, status
        
        # 只有在未停止且有数据时，才将数据放入队列
        if not self.stop_event.is_set() and in_data:
            self.audio_queue.put(in_data)
        
        # 返回继续标志，PyAudio 会继续调用此回调
        return (None, pyaudio.paContinue)

    def _process_audio(self) -> None:
        """
        音频处理主循环（在工作线程中运行）
        负责：
        1. 从队列获取原始音频数据
        2. 计算音量，进行语音活动检测
        3. 根据静音时长和最大时长切分语音片段
        4. 调用识别函数转写语音片段
        """
        # 缓冲区：存储当前正在累积的音频数据
        audio_buffer = []
        
        # 状态标志：是否正在说话（音量超过阈值）
        speech_started = False
        
        # 说话开始的时间戳（用于计算持续时间）
        speech_start_time = 0.0
        
        # 最后一次检测到声音的时间（用于计算静音时长）
        last_voice_time = 0.0
        
        # 每个音频块对应的时长（秒）
        chunk_seconds = self.config.frames_per_buffer / self.config.sample_rate

        # 主循环：持续处理直到收到停止信号且队列为空
        while not self.stop_event.is_set() or not self.audio_queue.empty() or audio_buffer:
            # 尝试从队列获取音频数据（超时0.2秒，避免死循环）
            try:
                data = self.audio_queue.get(timeout=0.2)
            except queue.Empty:
                data = None

            # 获取当前时间
            now = time.time()

            # 处理新收到的音频数据
            if data is not None:
                # 将 bytes 转换为 numpy 数组（int16 格式）
                samples = np.frombuffer(data, dtype=np.int16).astype(np.float32) / 32768.0
                
                # 计算音量（RMS 均方根）
                volume = float(np.sqrt(np.mean(np.square(samples)))) if samples.size else 0.0
                
                # 将数据添加到缓冲区
                audio_buffer.append(samples)

                # 语音活动检测：音量超过阈值视为有人在说话
                if volume >= self.config.volume_threshold:
                    if not speech_started:
                        # 刚开始说话，记录开始时间
                        speech_started = True
                        speech_start_time = now
                    # 更新最后检测到声音的时间
                    last_voice_time = now

            # 如果缓冲区为空，跳过后续处理
            if not audio_buffer:
                continue

            # 合并缓冲区中的所有音频数据
            buffered_audio = np.concatenate(audio_buffer)
            
            # 计算当前缓冲区音频的时长（秒）
            buffered_seconds = len(buffered_audio) / self.config.sample_rate
            
            # 计算当前的静音时长（仅当曾经说过话时）
            silence_elapsed = now - last_voice_time if speech_started else 0.0

            # 判断是否需要提交当前片段进行识别
            should_flush = False
            
            # 条件1：曾经说过话，且静音时长超过阈值（说话结束）
            if speech_started and silence_elapsed >= self.config.silence_seconds:
                should_flush = True
            # 条件2：曾经说过话，且缓冲区时长超过最大限制（避免过长音频）
            elif speech_started and buffered_seconds >= self.config.max_segment_seconds:
                should_flush = True
            # 条件3：任务已停止，且缓冲区有数据（最后的音频片段）
            elif self.stop_event.is_set() and buffered_seconds > 0:
                should_flush = True

            # 不需要提交，跳过本次循环
            if not should_flush:
                continue

            # 计算说话的实际时长
            min_duration = now - speech_start_time if speech_started else 0.0
            
            # 检查音频时长是否达到最短要求
            if speech_started and min_duration >= self.config.min_speech_seconds:
                # 提交转写任务
                self._transcribe_segment(buffered_audio)

            # 重置所有状态，准备处理下一段语音
            audio_buffer.clear()
            speech_started = False
            speech_start_time = 0.0
            last_voice_time = 0.0

            # 短暂休眠，避免循环过于频繁（尤其在没有新数据时）
            time.sleep(min(chunk_seconds, 0.05))

    def _transcribe_segment(self, audio: np.ndarray) -> None:
        """
        调用 Whisper 模型识别单个音频片段
        
        参数:
            audio: numpy 数组格式的音频数据（float32 类型，范围 -1 到 1）
        """
        try:
            # 调用 Whisper 模型进行转写
            # segments: 识别出的文本段（包含时间戳和文本内容）
            # info: 语言信息等元数据
            segments, info = self.model.transcribe(
                audio,
                language=self.config.language,           # 指定语言
                vad_filter=self.config.vad_filter,       # VAD 过滤
                word_timestamps=self.config.word_timestamps,  # 是否输出词级时间戳
            )

            # 收集所有识别出的文本
            texts = []
            items = []
            
            # 遍历每个识别段
            for segment in segments:
                text = segment.text.strip()      # 去除首尾空白
                if not text:                     # 跳过空文本
                    continue
                texts.append(text)
                items.append(
                    {
                        "start": round(segment.start, 2),   # 起始时间（秒）
                        "end": round(segment.end, 2),       # 结束时间（秒）
                        "text": text,                        # 识别出的文本
                    }
                )

            # 合并所有文本
            merged_text = "".join(texts).strip()
            
            # 如果没有有效文本，直接返回
            if not merged_text:
                return

            # 片段计数递增
            self.segment_index += 1
            
            # 构建输出数据
            payload = {
                "index": self.segment_index,                      # 片段序号
                "language": getattr(info, "language", self.config.language),  # 检测到的语言
                "duration": round(len(audio) / self.config.sample_rate, 2),   # 音频时长
                "text": merged_text,                              # 完整文本
                "segments": items,                                # 分段详情
                "timestamp": time.strftime("%Y-%m-%d %H:%M:%S"),  # 识别时间戳
            }
            
            # 调用回调函数输出结果
            self.on_text(payload)
            
        except Exception:
            # 识别失败时打印错误信息，但不中断程序
            print("A2T 转写失败:")
            print(traceback.format_exc())

    @staticmethod
    def _default_on_text(payload: dict) -> None:
        """
        默认的识别结果回调函数
        将结果以 JSON 格式打印到控制台
        
        参数:
            payload: 识别结果字典
        """
        print(json.dumps(payload, ensure_ascii=False))


def check_network() -> None:
    """
    检查网络连接状态
    提前验证模型下载镜像站是否可访问，避免运行时下载失败
    """
    try:
        # 尝试连接镜像站，超时5秒
        with urllib.request.urlopen("https://hf-mirror.com", timeout=5) as response:
            if response.status != 200:
                print("提示: hf-mirror.com 当前不可用，首次下载模型可能失败。")
    except Exception:
        # 网络异常时给出提示，但不阻止程序运行（如果模型已缓存则无需下载）
        print("提示: 无法连接 hf-mirror.com，若模型未缓存请检查网络。")


def main():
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
        自定义打印函数：只显示识别出的文本内容
        """
        print(f"[实时转写] {payload['text']}")
        print(f"debug:{payload}")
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


# 程序入口点
if __name__ == "__main__":
    main()