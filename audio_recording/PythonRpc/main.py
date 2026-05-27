from pathlib import Path

from Lib import RealtimeA2T, SentenceEvent, SherpaModelConfig


# 处理一句话结束后的最终结果
def handle_result(event: SentenceEvent) -> None:
    print(f"[final][{event.reason}] {event.text}")


# 处理中间识别结果
def handle_partial(event: SentenceEvent) -> None:
    print(f"\r[partial] {event.text}", end="", flush=True)


# 构建 sherpa-onnx 模型配置
def build_config() -> SherpaModelConfig:
    model_dir = (
        Path(__file__).resolve().parent
        / "models"
        / "sherpa-onnx-streaming-paraformer-bilingual-zh-en"
    )
    return SherpaModelConfig(
        model_type="paraformer",
        tokens=str(model_dir / "tokens.txt"),
        encoder=str(model_dir / "encoder.int8.onnx"),
        decoder=str(model_dir / "decoder.int8.onnx"),
        provider="cpu",
        num_threads=1,
        sample_rate=16000,
        feature_dim=80,
        rule1_min_trailing_silence=2.4,
        rule2_min_trailing_silence=1.2,
        rule3_min_utterance_length=20.0,
    )


def main() -> None:
    recognizer = RealtimeA2T(
        model_config=build_config(),
        on_result=handle_result,
        on_partial_result=handle_partial,
    )
    recognizer.start()
    print("开始离线实时识别，停止说话后会输出最终结果，按 Ctrl+C 退出。")

    try:
        while True:
            event = recognizer.wait_for_sentence(timeout=0.2)
            if event:
                print(f"\n[queue] 收到一句结束信号: {event.text}")
    except KeyboardInterrupt:
        final_event = recognizer.stop(flush_last=True)
        if final_event:
            print(f"\n[stop] 最后一条结果: {final_event.text}")
        print("\n已停止识别")


if __name__ == "__main__":
    main()
