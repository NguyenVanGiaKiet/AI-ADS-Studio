import sys

from vieneu import Vieneu


def main():
    if len(sys.argv) != 3:
        raise SystemExit("usage: generate_vieneu_speech.py <reference-audio> <output-wav>")

    try:
        text = sys.stdin.buffer.read().decode("utf-8").strip()
    except UnicodeDecodeError as error:
        raise SystemExit(f"speech text must be valid UTF-8: {error}") from error
    if not text:
        raise SystemExit("speech text is empty")

    tts = Vieneu(backend="onnx")
    audio = tts.infer(text, ref_audio=sys.argv[1], denoise=True)
    tts.save(audio, sys.argv[2])


if __name__ == "__main__":
    main()
