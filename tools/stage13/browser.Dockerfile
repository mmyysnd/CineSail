FROM mcr.microsoft.com/playwright:v1.65.1-noble
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
    ffmpeg gstreamer1.0-libav gstreamer1.0-plugins-ugly && rm -rf /var/lib/apt/lists/* \
    && npm install --prefix /opt/cinesail-qa --no-fund --no-audit --no-save --no-package-lock playwright-core@1.65.1
ENV PLAYWRIGHT_CORE=/opt/cinesail-qa/node_modules/playwright-core
