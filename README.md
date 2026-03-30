# Local Exchange

A secure, self-hosted file sharing server for your local network. Share files and text snippets across multiple computers over HTTPS with a single binary — no cloud, no accounts, no dependencies.

## Features

- **File sharing** — Browse, upload, download, and delete files through a web UI
- **Text snippets** — Share clipboard text across machines with auto-expiry
- **Real-time updates** — WebSocket notifications push file changes to all connected browsers instantly
- **Single binary** — One ~11MB executable, no runtime dependencies
- **Secure by default** — HTTPS with auto-generated TLS certificates, PSK authentication, rate limiting
- **Cross-platform** — Runs on Windows, macOS, and Linux

## How It Works

```
Machine A (Server)                   Machine B & C (Clients)
┌──────────────────────┐             ┌──────────────────┐
│  Go binary           │             │  Browser visits   │
│  Serves: C:\Shared\  │◄──HTTPS───►│  https://exchange │
│  Web UI + API        │             │  Login with PSK   │
│  WebSocket notifs    │             │  Browse/Upload/DL  │
└──────────────────────┘             └──────────────────┘
```

One machine runs the server, pointing at a shared folder. Other machines connect via browser to browse, upload, download, and delete files. All traffic is encrypted over HTTPS. Authentication uses a Pre-Shared Key (PSK) — a password you set at startup.

## Quick Start

### 1. Build

Requires [Go 1.22+](https://go.dev/dl/).

```bash
go build -ldflags "-s -w" -o local_exchange .
```

Or use the Makefile:

```bash
make build
```

Cross-compile for other platforms:

```bash
# Linux
GOOS=linux GOARCH=amd64 go build -ldflags "-s -w" -o local_exchange-linux .

# macOS (Apple Silicon)
GOOS=darwin GOARCH=arm64 go build -ldflags "-s -w" -o local_exchange-mac .
```

### 2. Run the Server

```bash
# Create a shared folder (if it doesn't exist)
mkdir shared

# Start the server
./local_exchange --shared-dir ./shared --psk "your-secret-key"
```

You'll see output like:

```
  Local Exchange
  ──────────────────────────────────
  Shared folder : C:\Users\you\shared
  Listening on  : https://0.0.0.0:8443
  Access URL    : https://192.168.4.103:8443
  TLS fingerprint: AB:CD:EF:...
  ──────────────────────────────────
```

### 3. Connect from Other Machines

1. Open `https://<server-ip>:8443` in a browser
2. Accept the self-signed certificate warning
3. Enter the PSK to log in
4. Browse, upload, download, and share files

### 4. (Optional) Add a Friendly Hostname

Instead of remembering the IP address, add an entry to your hosts file on each client machine.

**macOS/Linux** — edit `/etc/hosts`:

```
192.168.4.103    exchange
```

**Windows** — edit `C:\Windows\System32\drivers\etc\hosts`:

```
192.168.4.103    exchange
```

Now access via `https://exchange:8443`.

## Configuration

All options can be set via CLI flags or environment variables.

| Flag | Env Var | Default | Description |
|------|---------|---------|-------------|
| `--shared-dir` | `LX_SHARED_DIR` | *(required)* | Path to the shared directory |
| `--psk` | `LX_PSK` | *(required)* | Pre-shared key (min 8 characters) |
| `--port` | `LX_PORT` | `8443` | Server port |
| `--tls-cert` | `LX_TLS_CERT` | *(auto-generated)* | Path to TLS certificate file |
| `--tls-key` | `LX_TLS_KEY` | *(auto-generated)* | Path to TLS key file |
| `--rate-limit` | `LX_RATE_LIMIT` | `100` | Max requests per second per IP |
| `--max-upload` | `LX_MAX_UPLOAD` | `10737418240` (10GB) | Max upload size in bytes |
| `--snippet-max` | `LX_SNIPPET_MAX` | `100` | Max number of stored snippets |

## API

All endpoints (except `/healthz` and `/login`) require authentication via session cookie or `X-PSK` header.

### Files

| Method | Endpoint | Description |
|--------|----------|-------------|
| `GET` | `/files/{path}` | List directory or download file |
| `POST` | `/files/{path}` | Upload file(s) (multipart) |
| `PUT` | `/files/{path}` | Create directory |
| `DELETE` | `/files/{path}` | Delete file or empty directory |

### Snippets

| Method | Endpoint | Description |
|--------|----------|-------------|
| `GET` | `/snippets/` | List all snippets |
| `POST` | `/snippets/` | Create snippet (JSON: `{label, content, ttl}`) |
| `GET` | `/snippets/{id}` | Get snippet content |
| `DELETE` | `/snippets/{id}` | Delete snippet |

### Other

| Method | Endpoint | Description |
|--------|----------|-------------|
| `GET` | `/healthz` | Health check (no auth required) |
| `GET` | `/ws` | WebSocket for real-time file change notifications |

### Example: Upload via curl

```bash
curl -k -H "X-PSK: your-secret-key" \
  -F "file=@document.pdf" \
  https://192.168.4.103:8443/files/
```

### Example: Create snippet via curl

```bash
curl -k -H "X-PSK: your-secret-key" \
  -H "Content-Type: application/json" \
  -d '{"label":"my note","content":"hello from machine B","ttl":3600}' \
  https://192.168.4.103:8443/snippets/
```

## Security

- **TLS** — All traffic encrypted. Self-signed certificate auto-generated on first run, or provide your own via `--tls-cert` and `--tls-key`.
- **PSK authentication** — Constant-time comparison prevents timing attacks. Session cookies are HttpOnly, Secure, SameSite=Strict.
- **Rate limiting** — Per-IP token bucket (default 100 req/s) to prevent brute-force attacks.
- **Path traversal protection** — All file paths validated and resolved against the shared directory root. Symlink escape is blocked.
- **Security headers** — HSTS, X-Content-Type-Options, X-Frame-Options, Referrer-Policy on all responses.

## Firewall Setup

On the server machine, allow inbound connections on the server port.

**Windows (PowerShell as admin):**

```powershell
netsh advfirewall firewall add rule name="Local Exchange" dir=in action=allow protocol=TCP localport=8443
```

Also ensure the network is set to **Private** (Settings > Network & Internet > your connection > Private).

**macOS:**

No firewall changes needed by default. If the firewall is enabled, allow the binary in System Settings > Network > Firewall > Options.

**Linux:**

```bash
sudo ufw allow 8443/tcp
```

## Project Structure

```
local_exchange/
├── main.go                        # Entry point
├── Makefile                       # Build targets
├── internal/
│   ├── config/config.go           # CLI flags + env vars
│   ├── server/server.go           # HTTP server, TLS, routing
│   ├── auth/psk.go                # PSK auth + session management
│   ├── middleware/
│   │   ├── ratelimit.go           # Per-IP rate limiting
│   │   ├── logging.go             # Request logging
│   │   └── security.go            # Security headers
│   ├── files/
│   │   ├── service.go             # File operations (path-safe)
│   │   └── handler.go             # File HTTP handlers + web UI
│   ├── snippets/
│   │   ├── store.go               # In-memory snippet store
│   │   └── handler.go             # Snippet HTTP handlers + web UI
│   ├── notify/
│   │   ├── watcher.go             # fsnotify file watcher
│   │   └── hub.go                 # WebSocket broadcast hub
│   └── tlsutil/cert.go            # Self-signed TLS cert generation
```

## License

MIT
