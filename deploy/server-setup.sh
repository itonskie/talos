#!/usr/bin/env bash
# One-time root setup on minisforum-home. Safe to re-run: each step checks first.
#   1. Let Docker containers use the GPU (NVIDIA container toolkit).
#   2. Open the firewall (ufw) to the LAN for the ports the robot and Mac use.
# Run from the Mac with `make server-setup` (asks for your sudo password).
set -euo pipefail

LAN=192.168.1.0/24

# ---- 1. GPU for Docker ----
if docker info 2>/dev/null | grep -q nvidia; then
  echo "gpu: nvidia runtime already registered with Docker"
else
  curl -fsSL https://nvidia.github.io/libnvidia-container/gpgkey \
    | gpg --dearmor -o /usr/share/keyrings/nvidia-container-toolkit-keyring.gpg
  curl -fsSL https://nvidia.github.io/libnvidia-container/stable/deb/nvidia-container-toolkit.list \
    | sed 's#deb https://#deb [signed-by=/usr/share/keyrings/nvidia-container-toolkit-keyring.gpg] https://#g' \
    > /etc/apt/sources.list.d/nvidia-container-toolkit.list
  apt-get update
  apt-get install -y nvidia-container-toolkit
  nvidia-ctk runtime configure --runtime=docker
  systemctl restart docker
fi

# ---- 2. Firewall: LAN only ----
#   443, 8084  robot -> cloud TLS doors
#   8081       dashboard (Mac browser)
#   5353/udp   mDNS, so the robot can resolve escapepod.local
if ufw status | grep -q "^Status: active"; then
  ufw allow from "$LAN" to any port 443,8084,8081 proto tcp comment 'talos'
  ufw allow from "$LAN" to any port 5353 proto udp comment 'talos mdns'
  ufw status | grep -i talos
else
  echo "firewall: ufw inactive, nothing to open"
fi
