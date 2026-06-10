# Multi-stage build for Ratatoskr (Next.js frontend + Flask backend).

# ---- Stage 1: build the static frontend ----
FROM node:20-alpine AS frontend-builder
WORKDIR /build

# Dependencies are declared at the workspace root; install with the lockfile.
COPY package.json package-lock.json ./
COPY frontend/ ./frontend/
RUN npm ci

# Produces frontend/out (Next.js static export).
RUN npm run build

# ---- Stage 2: Python runtime ----
FROM python:3.11-slim
WORKDIR /app

# iptables + iproute2: exit-node (IPv6 gateway) feature.
# iputils-ping: device-book reachability checks.
RUN apt-get update && \
    apt-get install -y --no-install-recommends \
        iptables \
        iproute2 \
        iputils-ping \
        ca-certificates && \
    rm -rf /var/lib/apt/lists/*

COPY backend/requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt

COPY backend/ ./backend/
COPY --from=frontend-builder /build/frontend/out ./frontend/out

EXPOSE 8080
WORKDIR /app/backend
CMD ["python", "app.py"]
