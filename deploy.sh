#!/usr/bin/env bash
set -euo pipefail

APP_DIR="/home/ubuntu/vipbot-go"
SERVICE="vipbot-go.service"

sudo apt update
sudo apt install -y golang gcc
sudo mkdir -p "$APP_DIR"
sudo cp -r ./* "$APP_DIR/"
cd "$APP_DIR"

go mod download
go build -o vipbot .

if [ ! -f "$APP_DIR/.env" ]; then
  sudo cp .env.example .env
  echo "Edit $APP_DIR/.env with BOT_TOKEN and SUPER_ADMIN_ID, then run:"
  echo "sudo systemctl restart $SERVICE"
  exit 0
fi

sudo tee "/etc/systemd/system/$SERVICE" >/dev/null <<UNIT
[Unit]
Description=VIP Store Telegram Bot (Go)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=$APP_DIR
EnvironmentFile=$APP_DIR/.env
ExecStart=$APP_DIR/vipbot
Restart=always
RestartSec=3
LimitNOFILE=65535

[Install]
WantedBy=multi-user.target
UNIT

sudo systemctl daemon-reload
sudo systemctl enable "$SERVICE"
sudo systemctl restart "$SERVICE"
sudo systemctl --no-pager status "$SERVICE"
