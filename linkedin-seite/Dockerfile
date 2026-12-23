# syntax=docker/dockerfile:1.7
FROM python:3.12-slim@sha256:d348349087e79cfc52b4a3eda389c62ff9cee8f71f01cafb9e0f4e3e7eb70c14
LABEL org.opencontainers.image.version="0.4.3"
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1
WORKDIR /app
COPY requirements.lock ./
# Proxy/CA secret is build-only; absent on ordinary operator builds.
RUN --mount=type=secret,id=jnpt_ca,target=/run/secrets/build-ca.pem \
    if [ -f /run/secrets/build-ca.pem ]; then export PIP_CERT=/run/secrets/build-ca.pem; fi; \
    pip install --no-cache-dir --require-hashes -r requirements.lock
COPY --chown=65532:65532 linkedin_seite ./linkedin_seite
USER 65532:65532
ENTRYPOINT ["python", "-m", "linkedin_seite.server"]
