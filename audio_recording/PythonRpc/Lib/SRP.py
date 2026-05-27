from __future__ import annotations

import queue
import threading
import time
from dataclasses import dataclass
from pathlib import Path
from typing import Callable, Optional

import numpy as np

try:
    import sherpa_onnx
except ImportError as exc:  # pragma: no cover
    sherpa_onnx = None
    _SHERPA_IMPORT_ERROR = exc
else:
    _SHERPA_IMPORT_ERROR = None

try:
    import sounddevice as sd
except ImportError as exc:  # pragma: no cover
    sd = None
    _SOUNDDEVICE_IMPORT_ERROR = exc
else:
    _SOUNDDEVICE_IMPORT_ERROR = None


@dataclass
class SherpaModelConfig:
    model_type: str
    tokens: str
    encoder: str
    decoder: str
    joiner: str = ""
    provider: str = "cpu"
    num_threads: int = 1
    sample_rate: int = 16000
    feature_dim: int = 80
    decoding_method: str = "greedy_search"
    enable_endpoint_detection: bool = True
    rule1_min_trailing_silence: float = 2.4
    rule2_min_trailing_silence: float = 1.2
    rule3_min_utterance_length: float = 20.0

    # 获取模型路径字典
    # 返回:dict - 需要校验的模型文件
    def required_files(self) -> dict[str, str]:
        files = {
            "tokens": self.tokens,
            "encoder": self.encoder,
            "decoder": self.decoder,
        }
        if self.model_type == "transducer":
            files["joiner"] = self.joiner
        return files


@dataclass
class SentenceEvent:
    text: str
    is_final: bool
    timestamp: float
    reason: str


class RealtimeA2T:
    # 函数名 __init__ 简短描述函数作用
    # 参数:model_config - sherpa-onnx 模型配置
    # 参数:on_result - 最终句子结果回调
    # 参数:on_partial_result - 中间结果回调
    # 参数:on_error - 异常回调
    # 参数:sample_rate - 录音采样率
    # 参数:chunk_ms - 每次读取音频时长
    # 返回:None - 无返回
    # 说明:支持离线实时识别,支持停顿断句,支持事件队列取结果
    def __init__(
        self,
        model_config: SherpaModelConfig,
        on_result: Optional[Callable[[SentenceEvent], None]] = None,
        on_partial_result: Optional[Callable[[SentenceEvent], None]] = None,
        on_error: Optional[Callable[[Exception], None]] = None,
        sample_rate: Optional[int] = None,
        chunk_ms: int = 100,
    ) -> None:
        self.model_config = model_config
        self.on_result = on_result
        self.on_partial_result = on_partial_result
        self.on_error = on_error
        self.sample_rate = sample_rate or model_config.sample_rate
        self.chunk_ms = chunk_ms
        self.samples_per_read = int(self.sample_rate * self.chunk_ms / 1000)

        self._recognizer = None
        self._stream = None
        self._recording_thread: Optional[threading.Thread] = None
        self._running = False
        self._stop_event = threading.Event()
        self._sentence_event = threading.Event()
        self._result_queue: "queue.Queue[SentenceEvent]" = queue.Queue()
        self._last_partial_text = ""
        self._latest_result: Optional[SentenceEvent] = None

    # 函数名 start 简短描述函数作用
    # 参数:无
    # 返回:None - 无返回
    # 说明:初始化识别器,启动后台录音线程
    def start(self) -> None:
        if self._running:
            return

        self._ensure_dependencies()
        self._ensure_model_files()
        self._recognizer = self._create_recognizer()
        self._stream = self._recognizer.create_stream()
        self._stop_event.clear()
        self._sentence_event.clear()
        self._last_partial_text = ""
        self._running = True
        self._recording_thread = threading.Thread(
            target=self._record_loop,
            name="RealtimeA2TThread",
            daemon=True,
        )
        self._recording_thread.start()

    # 函数名 stop 简短描述函数作用
    # 参数:flush_last - 停止时是否输出尾部识别结果
    # 返回:Optional[SentenceEvent] - 最后一条结果
    # 说明:停止线程,可在退出前补发最后一句
    def stop(self, flush_last: bool = True) -> Optional[SentenceEvent]:
        if not self._running:
            return self._latest_result

        self._stop_event.set()
        self._running = False
        if self._recording_thread and self._recording_thread.is_alive():
            self._recording_thread.join(timeout=3)

        if flush_last:
            self._flush_current_result(reason="manual_stop")
        return self._latest_result

    # 函数名 wait_for_sentence 简短描述函数作用
    # 参数:timeout - 等待秒数
    # 返回:Optional[SentenceEvent] - 一句结束后的结果
    # 说明:可阻塞等待一句话结束,适合 RPC/轮询调用
    def wait_for_sentence(self, timeout: Optional[float] = None) -> Optional[SentenceEvent]:
        try:
            event = self._result_queue.get(timeout=timeout)
        except queue.Empty:
            return None
        return event

    # 函数名 poll_sentence 简短描述函数作用
    # 参数:无
    # 返回:Optional[SentenceEvent] - 当前可取结果
    # 说明:非阻塞获取一句结束事件
    def poll_sentence(self) -> Optional[SentenceEvent]:
        try:
            return self._result_queue.get_nowait()
        except queue.Empty:
            return None

    # 函数名 wait_for_sentence_signal 简短描述函数作用
    # 参数:timeout - 等待秒数
    # 返回:bool - 是否收到一句结束信号
    # 说明:只关注信号不取文本时可用
    def wait_for_sentence_signal(self, timeout: Optional[float] = None) -> bool:
        is_set = self._sentence_event.wait(timeout=timeout)
        if is_set:
            self._sentence_event.clear()
        return is_set

    # 函数名 latest_result 简短描述函数作用
    # 参数:无
    # 返回:Optional[SentenceEvent] - 最近一次最终结果
    # 说明:配合 wait_for_sentence_signal 使用
    @property
    def latest_result(self) -> Optional[SentenceEvent]:
        return self._latest_result

    # 函数名 is_running 简短描述函数作用
    # 参数:无
    # 返回:bool - 是否正在录音识别
    # 说明:用于外部状态判断
    @property
    def is_running(self) -> bool:
        return self._running

    # 校验依赖
    def _ensure_dependencies(self) -> None:
        if sherpa_onnx is None:
            raise ImportError(
                "缺少 sherpa-onnx，请先执行: pip install sherpa-onnx"
            ) from _SHERPA_IMPORT_ERROR
        if sd is None:
            raise ImportError(
                "缺少 sounddevice，请先执行: pip install sounddevice"
            ) from _SOUNDDEVICE_IMPORT_ERROR

    # 校验模型文件
    def _ensure_model_files(self) -> None:
        for name, file_path in self.model_config.required_files().items():
            if not file_path:
                raise ValueError(f"{name} 模型路径未配置")
            if not Path(file_path).is_file():
                raise FileNotFoundError(f"{name} 模型文件不存在: {file_path}")

    # 创建识别器
    def _create_recognizer(self):
        common_kwargs = {
            "tokens": self.model_config.tokens,
            "encoder": self.model_config.encoder,
            "decoder": self.model_config.decoder,
            "num_threads": self.model_config.num_threads,
            "sample_rate": self.model_config.sample_rate,
            "feature_dim": self.model_config.feature_dim,
            "enable_endpoint_detection": self.model_config.enable_endpoint_detection,
            "rule1_min_trailing_silence": self.model_config.rule1_min_trailing_silence,
            "rule2_min_trailing_silence": self.model_config.rule2_min_trailing_silence,
            "rule3_min_utterance_length": self.model_config.rule3_min_utterance_length,
            "provider": self.model_config.provider,
        }

        model_type = self.model_config.model_type.lower()
        if model_type == "transducer":
            return sherpa_onnx.OnlineRecognizer.from_transducer(
                joiner=self.model_config.joiner,
                decoding_method=self.model_config.decoding_method,
                **common_kwargs,
            )

        if model_type == "paraformer":
            return sherpa_onnx.OnlineRecognizer.from_paraformer(**common_kwargs)

        raise ValueError("model_type 仅支持: transducer 或 paraformer")

    # 录音识别主循环
    def _record_loop(self) -> None:
        try:
            with sd.InputStream(
                channels=1,
                dtype="float32",
                samplerate=self.sample_rate,
                blocksize=self.samples_per_read,
            ) as stream:
                while not self._stop_event.is_set():
                    samples, _ = stream.read(self.samples_per_read)
                    self._accept_samples(samples.reshape(-1))
        except Exception as exc:  # pragma: no cover
            self._notify_error(exc)
        finally:
            self._running = False

    # 喂给识别器并持续解码
    def _accept_samples(self, samples: np.ndarray) -> None:
        if self._stream is None or self._recognizer is None:
            return

        self._stream.accept_waveform(self.sample_rate, samples)

        while self._recognizer.is_ready(self._stream):
            self._recognizer.decode_stream(self._stream)
            self._emit_partial_if_needed()
            if self._recognizer.is_endpoint(self._stream):
                self._flush_current_result(reason="endpoint")
                self._recognizer.reset(self._stream)

    # 输出中间结果
    def _emit_partial_if_needed(self) -> None:
        if self._recognizer is None or self._stream is None:
            return

        partial_text = self._extract_text(self._recognizer.get_result(self._stream))
        if not partial_text or partial_text == self._last_partial_text:
            return

        self._last_partial_text = partial_text
        if self.on_partial_result:
            self.on_partial_result(
                SentenceEvent(
                    text=partial_text,
                    is_final=False,
                    timestamp=time.time(),
                    reason="partial",
                )
            )

    # 输出最终结果
    def _flush_current_result(self, reason: str) -> None:
        if self._recognizer is None or self._stream is None:
            return

        text = self._extract_text(self._recognizer.get_result(self._stream))
        self._last_partial_text = ""
        if not text:
            return

        event = SentenceEvent(
            text=text,
            is_final=True,
            timestamp=time.time(),
            reason=reason,
        )
        self._latest_result = event
        self._result_queue.put(event)
        self._sentence_event.set()

        if self.on_result:
            self.on_result(event)

    # 兼容不同版本返回对象
    def _extract_text(self, result) -> str:
        if result is None:
            return ""
        if isinstance(result, str):
            return result.strip()
        text = getattr(result, "text", "")
        if isinstance(text, str):
            return text.strip()
        return str(result).strip()

    # 通知错误
    def _notify_error(self, exc: Exception) -> None:
        if self.on_error:
            self.on_error(exc)
            return
        raise exc
