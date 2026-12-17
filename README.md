# VIP Store Bot — Go Migration

This is a Go migration of the supplied Python Telegram store bot.

## Included
- Existing SQLite schema (`store.db`) compatible with the Python bot
- Store/products and demo media
- Payment QR + UPI flow
- Payment proof via photo or 12-digit UTR
- Manual approval/rejection
- 1st/2nd auto-approve and activation-fee flow
- Admin dashboard, stats, recent orders
- Plan add/edit/delete/price/link management
- Admin management
- Broadcasts with bounded pacing
- Global demo media
- Settings for UPI, owner, welcome/how-to-use/report messages
- Premium/custom emoji IDs read from Telegram message entities
- Live active-user/peak stats
- Go long-polling and concurrent update handling

## Build on Ubuntu/AWS

```bash
sudo apt update
sudo apt install -y golang gcc
cd /home/ubuntu/vipbot-go
go mod download
go build -o vipbot .
```

Set environment variables from `.env.example` (systemd `EnvironmentFile` is recommended), then run:

```bash
./vipbot
```

**Important:** test this Go build against a copy of the production `store.db` before switching the live service. Keep the Python bot stopped while the Go bot is using the same Telegram token to avoid competing long-pollers.
