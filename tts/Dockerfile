FROM python:3.12-slim

ENV PIP_DISABLE_PIP_VERSION_CHECK=1 \
    PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1

RUN python3 -m pip --timeout 300 --retries 10 install --no-cache-dir "piper-tts[http]"

EXPOSE 5000
