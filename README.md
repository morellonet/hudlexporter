# hudlexporter

[![CI](https://github.com/morellonet/hudlexporter/actions/workflows/ci.yml/badge.svg)](https://github.com/morellonet/hudlexporter/actions/workflows/ci.yml)
[![Daily Security Maintenance](https://github.com/morellonet/hudlexporter/actions/workflows/security-maintenance.yml/badge.svg)](https://github.com/morellonet/hudlexporter/actions/workflows/security-maintenance.yml)
[![Release](https://github.com/morellonet/hudlexporter/actions/workflows/release.yml/badge.svg)](https://github.com/morellonet/hudlexporter/actions/workflows/release.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

A single-binary, cross-platform Go CLI with `yt-dlp`-style ergonomics for exporting full games, multi-angle recordings, and time-sliced playlist clips from Hudl.

Latest release: [**v0.1.5**](https://github.com/morellonet/hudlexporter/releases/latest) <!-- x-release-please-version -->

![hudlexporter Quick Start walkthrough on macOS](docs/quickstart-demo.gif)

---

## Quick Start

Follow these 3 steps to download any Hudl game or clip playlist. All download commands below automatically fetch the newest version.

### 1. Download `hudlexporter` (one-time)

#### Mac (open **Terminal**)

**Recommended — Homebrew** (installs both `hudlexporter` and `ffmpeg` automatically; if you don't have Homebrew yet, install it from [brew.sh](https://brew.sh)):

```bash
brew tap morellonet/hudlexporter https://github.com/morellonet/hudlexporter && (brew trust morellonet/hudlexporter 2>/dev/null || true) && brew install hudlexporter
```

To update to the newest version anytime:

```bash
brew update && brew upgrade hudlexporter
```

*(Without Homebrew, download the latest Apple Silicon binary directly after installing `ffmpeg`:)*

```bash
curl -fsSL "https://github.com/morellonet/hudlexporter/releases/latest/download/hudlexporter-darwin-arm64.tar.gz" | tar -xz hudlexporter && chmod +x hudlexporter
```

#### Windows (open **PowerShell**)

First, install `ffmpeg` (one-time, then **close and reopen PowerShell**):

```powershell
winget install Gyan.FFmpeg
```

Download the latest `hudlexporter`:

```powershell
$a = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }; Invoke-WebRequest "https://github.com/morellonet/hudlexporter/releases/latest/download/hudlexporter-windows-$a.zip" -OutFile h.zip; Expand-Archive h.zip . -Force; Remove-Item h.zip
```

#### Linux (open **Terminal**)

```bash
sudo apt install -y ffmpeg
```

```bash
arch=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/'); curl -fsSL "https://github.com/morellonet/hudlexporter/releases/latest/download/hudlexporter-linux-${arch}.tar.gz" | tar -xz hudlexporter && chmod +x hudlexporter
```

### 2. Sign in to Hudl (one-time)

Run this command—a normal browser window will open to Hudl. Sign in as usual and the window will close automatically when done:

- **Mac / Linux:**
  ```bash
  ./hudlexporter login
  ```
- **Windows (PowerShell):**
  ```powershell
  .\hudlexporter.exe login
  ```

### 3. Paste a Hudl link to download

Open the game, video, or clip playlist in your browser, copy the web address from the address bar, and paste it between the quotes:

- **Download a full game or every clip in a playlist:**
  ```bash
  ./hudlexporter "PASTE_HUDL_LINK_HERE"
  ```
- **See the list of clips in a playlist first (without downloading):**
  ```bash
  ./hudlexporter --list-clips "PASTE_HUDL_LINK_HERE"
  ```
- **Download only specific clips (e.g., clips 1 and 3–5) combined into one MP4:**
  ```bash
  ./hudlexporter --clips 1,3-5 --merge -o "Highlights.mp4" "PASTE_HUDL_LINK_HERE"
  ```

> **Windows users:** Replace `./hudlexporter` with `.\hudlexporter.exe` in the commands above.

<details>
<summary>View text transcript of the walkthrough above</summary>

```text
coach@macbook ~/Movies % ./hudlexporter login
[auth] Opening Google Chrome for Hudl sign-in...
[auth] Sign in to your Hudl account in the browser window.
[auth] ✓ Sign-in successful! Session saved for future runs.

coach@macbook ~/Movies % ./hudlexporter --list-clips "https://app.hudl.com/watch/team/104829/analyze?v=UGxheWxpc3Q5ZjNhYjEyYzQ4ZDc="
[extract] Loading https://app.hudl.com/watch/team/104829/analyze?v=UGxheWxpc3Q5ZjNhYjEyYzQ4ZDc=
Title: Varsity vs Eastside Highlights (5 clips found)

#    FMT    DURATION   RANGE             ANGLE      TITLE
---  ----   --------   ---------------   --------   -----
1    HLS    00:24      0:12:08-0:12:32   Tactical   Q1 Opening Goal
2    HLS    00:18      0:27:41-0:27:59   Tactical   Q1 Corner Save
3    HLS    00:31      0:44:10-0:44:41   Tactical   Q2 Counter Attack
4    HLS    00:22      1:05:19-1:05:41   Tactical   Q2 Penalty Kick
5    HLS    00:29      1:18:04-1:18:33   Tactical   Final Minute Winner

Available camera angles: Tactical, Left, Center, Right

coach@macbook ~/Movies % ./hudlexporter --clips 1,3,5 --merge -o "Highlights.mp4" "https://app.hudl.com/watch/team/104829/analyze?v=UGxheWxpc3Q5ZjNhYjEyYzQ4ZDc="
[extract] Loading https://app.hudl.com/watch/team/104829/analyze?v=UGxheWxpc3Q5ZjNhYjEyYzQ4ZDc=
Title: Varsity vs Eastside Highlights (5 clips found)
[1/3] Q1 Opening Goal (0:12:08 -> 0:12:32 · 24.0s)
  ██████████████████████ 100%  16.4 MiB · 24.8x
[2/3] Q2 Counter Attack (0:44:10 -> 0:44:41 · 31.0s)
  ██████████████████████ 100%  21.2 MiB · 28.1x
[3/3] Final Minute Winner (1:18:04 -> 1:18:33 · 29.0s)
  ██████████████████████ 100%  19.8 MiB · 26.4x
[merge] Combining 3 clips into Highlights.mp4...
✓ Exported Highlights.mp4 (57.4 MiB)

coach@macbook ~/Movies % ls -lh Highlights.mp4
-rw-r--r--  1 coach  staff    57M Dec  6 10:42 Highlights.mp4
```

</details>

---

## How It Works

Hudl is a single-page application authenticated via Auth0 (`identity.hudl.com`) that delivers footage as HLS (`.m3u8`) master manifests (or direct `.mp4` streams). On Hudl's Analyze/Watch player (`app.hudl.com/watch/...`), user-created playlist clips are **time-range slices** (`startTimeMs`–`endTimeMs`) mapped onto full-game streams across one or more camera angles (`Tactical`, `Left`, `Center`, `Right`).

`hudlexporter` drives a persistent Chromium profile over the Chrome DevTools Protocol (CDP), intercepts Hudl's GraphQL and media requests in-flight, and delegates fast, lossless segment extraction and reassembly to `ffmpeg`.

```mermaid
flowchart TD
    URL["1. User pastes Hudl URL<br/>(hudl.com/video, /library, app.hudl.com/watch)"] --> Auth{"2. Persistent Chromium<br/>Profile Authenticated?"}

    Auth -->|No / Expired| Login["Interactive Browser Login<br/>(identity.hudl.com / Auth0 / SSO / MFA)<br/>Session saved in OS AppData (0700)"]
    Login --> Load
    Auth -->|Yes| Load["3. Headless CDP Page Load<br/>(Chrome / Brave / Edge / Arc / Chromium)"]

    Load --> Intercept["4. CDP Network Interception<br/>NetworkRequestWillBeSent &<br/>NetworkResponseReceived"]

    Intercept --> GQL["Hudl GraphQL Payloads<br/>(playlistsByIds / videosByIds)<br/>• Clip titles & order<br/>• startTimeMs / endTimeMs<br/>• Camera angles (streams[])"]
    Intercept --> Media["Direct Media Fallback<br/>• HLS master (.m3u8) deduped<br/>• Direct .mp4 + DOM sources"]
    Intercept --> Cookies["Session Headers & Cookies<br/>(Referer, Origin, UA, Cookie)"]

    GQL --> Resolve["5. Clip & Angle Resolver<br/>• Apply --clips (1,3-5)<br/>• Apply --angle (Tactical/Left/all)<br/>• Strip fragments & pick stream"]
    Media --> Resolve
    Cookies --> Resolve

    Resolve -->|HLS / Time-sliced Clip| FFmpeg["6a. FFmpeg Segment Extraction<br/>-ss start -i master.m3u8 -t duration<br/>-c copy -bsf:a aac_adtstoasc<br/>-avoid_negative_ts make_zero -movflags +faststart"]
    Resolve -->|Full Progressive MP4| Direct["6b. Streaming HTTP Download<br/>Atomic .part write + ETA"]

    FFmpeg --> MergeCheck{"--merge?"}
    Direct --> MergeCheck
    MergeCheck -->|Yes| Concat["7. Lossless Concat Reassembly<br/>ffmpeg -f concat -safe 0 -c copy<br/>-movflags +faststart"]
    MergeCheck -->|No| Out["Final MP4 File(s)"]
    Concat --> Out
```

### Why Clip Extraction Is Fast

For playlist clips, `hudlexporter` places `-ss <startTime>` **before** `-i <master.m3u8>` in `ffmpeg`. `ffmpeg` parses the HLS segment durations and downloads **only the `.ts`/`.m4s` segments covering that clip's window** (typically a few seconds of wall-clock time and tens of megabytes) rather than downloading a multi-gigabyte full-game stream. Stream copy (`-c copy`) remuxes losslessly without re-encoding, snapping cleanly to the nearest HLS keyframe boundary.

---

## Installation

### Homebrew (macOS & Linux — Recommended on Mac)

This repository includes an automatically maintained Homebrew formula ([`Formula/hudlexporter.rb`](Formula/hudlexporter.rb)) that installs both `hudlexporter` and its `ffmpeg` dependency:

```bash
# Install
brew tap morellonet/hudlexporter https://github.com/morellonet/hudlexporter
brew trust morellonet/hudlexporter   # required on Homebrew 5+
brew install hudlexporter

# Keep up to date whenever new releases or security patches ship
brew update && brew upgrade hudlexporter
```

### Prebuilt Binaries (All Platforms)

Download the latest archive for your OS and architecture from [**GitHub Releases**](https://github.com/morellonet/hudlexporter/releases/latest):

| Platform | Architecture | Direct Latest Download |
|---|---|---|
| macOS | Apple Silicon (`arm64`) | [`hudlexporter-darwin-arm64.tar.gz`](https://github.com/morellonet/hudlexporter/releases/latest/download/hudlexporter-darwin-arm64.tar.gz) |
| Linux | x86_64 (`amd64`) | [`hudlexporter-linux-amd64.tar.gz`](https://github.com/morellonet/hudlexporter/releases/latest/download/hudlexporter-linux-amd64.tar.gz) |
| Linux | ARM64 (`arm64`) | [`hudlexporter-linux-arm64.tar.gz`](https://github.com/morellonet/hudlexporter/releases/latest/download/hudlexporter-linux-arm64.tar.gz) |
| Windows | x86_64 (`amd64`) | [`hudlexporter-windows-amd64.zip`](https://github.com/morellonet/hudlexporter/releases/latest/download/hudlexporter-windows-amd64.zip) |
| Windows | ARM64 (`arm64`) | [`hudlexporter-windows-arm64.zip`](https://github.com/morellonet/hudlexporter/releases/latest/download/hudlexporter-windows-arm64.zip) |

Versioned archives (`hudlexporter_<version>_<os>_<arch>.*`), `compose.yaml`, `checksums.txt` (SHA-256), and GitHub Artifact Build Provenance Attestations are attached to every release.

### From Source (Go 1.27+)

```bash
go install github.com/morellonet/hudlexporter/cmd/hudlexporter@latest
```

### Prerequisites

1. **`ffmpeg`** (required for HLS `.m3u8` remuxing, clip slicing, and `--merge`):
   - **macOS:** `brew install ffmpeg`
   - **Windows:** `winget install Gyan.FFmpeg`
   - **Linux:** `sudo apt install ffmpeg` (or distro equivalent)
2. **Chromium-based browser:** Auto-detects Google Chrome, Brave, Microsoft Edge, Arc, Chromium, or Vivaldi. If none is installed, `hudlexporter` automatically downloads a standalone Chromium binary on first use.

---

## Self-Hosted Web App (Docker Compose)

For teams or coaches who prefer a **zero-install browser experience** (on laptops, iPads, or phones), `hudlexporter` also ships as a minimalistic, hardened Linux Docker image (`ghcr.io/morellonet/hudlexporter`) runnable anywhere with Docker Compose.

![hudlexporter Web UI walkthrough](docs/web-demo.gif)

### Built Around the Consistent `hudlexporter` CLI

The web server (`hudlexporter-web`) does **not** re-implement Hudl authentication, GraphQL parsing, or `ffmpeg` extraction. Instead, it is a thin Go HTTP/SSE wrapper (with a zero-dependency `<20 KB` HTML5/CSS/JS frontend embedded via `//go:embed`) that invokes the exact same `hudlexporter` CLI binary as isolated subprocesses:

- **Inspect once:** Runs `hudlexporter --list-clips --json --save-extract <tmp>` in the visitor's isolated session directory and caches the snapshot for 15 minutes.
- **Export without re-launching Chromium:** Runs `hudlexporter --from-json <tmp> --progress-json` with the selected clips, camera angle, quality, and merge flag, streaming NDJSON progress straight to native HTML5 `<progress>` bars over Server-Sent Events (SSE).
- **Fast RAM-backed delivery:** Writes clipped/merged `.mp4` files (or zero-compression `Store` `.zip` archives for multiple unmerged clips) to `tmpfs` and serves them directly to the browser with `Content-Length` and byte-range support before automatic TTL cleanup.
- **Installable Mobile PWA (iOS & Android):** Includes a Web App Manifest (`/manifest.webmanifest`), Service Worker (`/sw.js`), branded adaptive icons, a permanently dismissible install reminder, RFC 8291/8292 Web Push (VAPID) OS notifications for clip discovery and completed downloads (even when backgrounded), and OS-native saving via the Web Share Sheet (`Save to Photos / Share…` + `Save to Files`).

```mermaid
flowchart LR
    Browser["Browser UI (HTML5 + SSE)<br/>Paste URL · Pick Clips/Angle · Download"]
    Web["hudlexporter-web (Go)<br/>• Per-User Isolated Sessions<br/>• 15m Inspect Cache + Job Queue<br/>• Embedded Static Assets (//go:embed)"]
    CLI["hudlexporter CLI Subprocess<br/>• --list-clips --json --save-extract<br/>• --from-json --progress-json<br/>• Headless Chromium + FFmpeg"]
    Tmp["tmpfs /tmp (RAM Disk)<br/>noexec, nosuid, nodev · Auto-TTL"]

    Browser <-->|"HTTPS · SSE Progress · Binary Auth Canvas"| Web
    Web -->|"Subprocess exec + NDJSON"| CLI
    CLI -->|"Lossless .mp4 / Store .zip"| Tmp
    Tmp -->|"http.ServeContent"| Browser
```

### Deploy with Docker Compose

Download [`compose.yaml`](compose.yaml) (also attached to every GitHub Release alongside `env.example` and `config/users.example.txt`) and start the container:

```bash
mkdir -p data config
curl -fsSLO https://raw.githubusercontent.com/morellonet/hudlexporter/main/compose.yaml
docker compose up -d
```

Open `http://127.0.0.1:8080` in any browser (set `HUDLEXPORTER_BIND=8080` in `.env` to listen on all interfaces). Each visitor signs into their own isolated Hudl session inside the browser modal (stored in `./data` and automatically pruned after `HUDLEXPORTER_SESSION_TTL`).

### Authentication (Google OAuth + `users.txt`)

When `config/users.txt` does **not** exist, `hudlexporter` runs in zero-friction open mode. To restrict access to authorized coaches or family members using **Google Sign-In** and/or **manually created password accounts**:

1. Copy the example config files and restrict their permissions:
   ```bash
   curl -fsSLO https://raw.githubusercontent.com/morellonet/hudlexporter/main/env.example
   curl -fsSL https://raw.githubusercontent.com/morellonet/hudlexporter/main/config/users.example.txt -o config/users.txt
   cp env.example .env
   chmod 600 .env config/users.txt
   ```
2. Add users to `config/users.txt` (mounted **read-only** at `/config/users.txt` and hot-reloaded automatically — no container restart needed):
   ```text
   # Format: <name>  <password | google>  [disabled]
   coach@example.com       google
   assistant@example.com   google
   guest-coach             strong-passphrase-123
   # former-coach          old-password           disabled
   ```
3. Configure `.env`:
   - Set `SESSION_KEY` (`openssl rand -hex 32`) so signed 180-day login cookies survive container restarts.
   - For Google Sign-In, create a Web Application OAuth client in Google Cloud Console with authorized redirect URI `https://<your-domain>/auth/google/callback`, then set `BASE_URL`, `GOOGLE_CLIENT_ID`, and `GOOGLE_CLIENT_SECRET` in `.env`.
   - When running behind a reverse proxy (Caddy/Nginx/Traefik), set `TRUSTED_PROXIES` (e.g. `172.16.0.0/12,10.0.0.0/8,127.0.0.1/32`) for accurate rate-limit IP tracking.
4. Start or reload with `docker compose up -d`. Each signed-in user gets their own isolated Hudl browser session bound to their account.

| Environment Variable | Default | Description |
|---|---|---|
| `HUDLEXPORTER_BIND` | `127.0.0.1:8080` | Host bind address (`8080` to expose on LAN, or attach to a reverse-proxy network) |
| `PUID` / `PGID` | `1000` / `1000` | Unprivileged container UID/GID matching `./data` and `./config` ownership |
| `SESSION_KEY` | *(random)* | HMAC key for signed session & OAuth cookies (`openssl rand -hex 32`) |
| `BASE_URL` | *(empty)* | External HTTPS origin for Google OAuth callback (`https://hudl.example.com`) |
| `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET` | *(empty)* | Google OAuth 2.0 credentials (uses Authorization Code + PKCE `S256` + `nonce`) |
| `TRUSTED_PROXIES` | *(empty)* | Comma-separated proxy CIDRs trusted for `X-Real-IP` login rate limiting |
| `HUDLEXPORTER_ACCESS_CODE` | *(empty)* | Optional legacy shared passcode (ignored when `config/users.txt` exists) |
| `HUDLEXPORTER_MAX_CONCURRENT` | `2` | Maximum concurrent CLI/`ffmpeg` export jobs (extra requests queue cleanly) |
| `HUDLEXPORTER_MAX_LOGIN_SESSIONS` | `3` | Maximum concurrent interactive Hudl browser sign-in windows |
| `HUDLEXPORTER_SESSION_TTL` | `24h` | Idle timeout before per-user Hudl browser profiles are pruned |
| `HUDLEXPORTER_JOB_TTL` | `30m` | Retention period for completed download files in `tmpfs` |

### Resource Sizing & Tuning

Because `hudlexporter` runs headless Chromium alongside concurrent `ffmpeg` remuxes and RAM-staged MP4 exports, [`compose.yaml`](compose.yaml) sets explicit container resource limits with room to scale up on larger hosts:

| Compose Setting | Default | High-Capacity Example | Guidance |
|---|---|---|---|
| `cpus` | `4` | `8` | Parallel HLS segment fetches, Chromium page rendering, and lossless `ffmpeg` remuxing |
| `mem_limit` / `memswap_limit` | `6g` / `6g` | `16g` / `16g` | Match both values to disable swap thrashing; must cover Chromium/FFmpeg RSS (~350–600 MiB/session) **plus** `/tmp` `tmpfs` (which counts toward `mem_limit` on Linux cgroups v2) |
| `tmpfs` (`/tmp`) | `4g` | `10g` | RAM disk for staged `.mp4`/`.zip` exports (full-game 1080p Hudl exports are ~1.5–3.5 GiB; merging briefly uses ~2× final size). Keep at least 2 GiB below `mem_limit` |
| `pids_limit` | `512` | `1024` | Each headless Chromium instance spawns ~60–110 threads plus `ffmpeg` workers; scale up if increasing `HUDLEXPORTER_MAX_CONCURRENT` or `HUDLEXPORTER_MAX_LOGIN_SESSIONS` |
| `shm_size` | `1g` | `2g` | Chromium `/dev/shm` shared memory for rendering & screencast frames (`<512m` risks tab crashes) |
| `ulimits.nofile` | `8192` | `16384` | Open file descriptor headroom for Chromium, parallel HLS sockets, and SSE/WebSocket streams |
| Disk (`./data` & logs) | bounded | bounded | Root FS is `read_only: true` and exports stay in `tmpfs`; only per-user profiles write to `./data` (~20–80 MiB/user, auto-pruned by `HUDLEXPORTER_SESSION_TTL`), and JSON logs rotate at 30 MiB max |

### Container Security Hardening

Both [`Dockerfile`](Dockerfile) and [`compose.yaml`](compose.yaml) follow a minimal, defense-in-depth profile:
- **Minimal Alpine Linux base (`alpine:3.21`):** Multi-stage static Go build with a strict allowlist [`.dockerignore`](.dockerignore) (`.env` and `config/users.txt` never enter the build context). Runtime contains only `chromium`, `ffmpeg`, `ca-certificates`, `tzdata`, `tini`, and `font-noto`. Multi-arch images (`linux/amd64` and `linux/arm64`) are published to GHCR with SBOM and build provenance attestations.
- **Unprivileged & resource-bounded:** Runs as non-root `${PUID}:${PGID}` (`1000:1000`) with root-owned `0555` binaries, `read_only: true`, `./config:/config:ro`, `cap_drop: [ALL]`, `no-new-privileges:true`, `cpus: 4`, `mem_limit: 6g`, `memswap_limit: 6g`, `pids_limit: 512`, `shm_size: 1g`, and `nofile: 8192`.
- **RAM-only scratch space & bounded disk:** `/tmp` is mounted as `tmpfs` (`size=4g`, sized for full-game 1080p exports while leaving 2g process headroom inside `mem_limit`) with `noexec,nosuid,nodev` and `0700` ownership so Chromium caches and temporary MP4 segments never hit disk. Only per-user browser profiles write to `./data` (auto-pruned after `HUDLEXPORTER_SESSION_TTL`), and JSON logs rotate at 30 MiB max.
- **Verified in CI & scanned daily:** Every CI run validates `compose.yaml`, builds the image, boots it with full read-only/dropped-capability flags in both open and `/config/users.txt` authenticated modes, and checks `/healthz` + login enforcement. Daily Trivy scans automatically detect and rebuild the image whenever fixable OS, Chromium, or `ffmpeg` CVEs ship upstream.

---

## Usage

### 1. One-Time Sign-In

```bash
hudlexporter login
```

Opens a visible browser window to Hudl's login page (`identity.hudl.com`). Email/password, SSO, and MFA work natively; credentials never pass through the CLI. Once Hudl redirects into the authenticated app, the window closes and the profile is persisted locally with `0700` permissions:

- **macOS:** `~/Library/Application Support/hudlexporter/`
- **Windows:** `%AppData%\hudlexporter\`
- **Linux:** `~/.config/hudlexporter/` (or `$XDG_CONFIG_HOME/hudlexporter/`)

> If you skip `login` (or your session expires), running `hudlexporter <url>` automatically prompts interactive sign-in and resumes extraction once authenticated.

### 2. Inspect and Export

```bash
# Check saved session, detected browser, and ffmpeg path
hudlexporter status
hudlexporter status --verify

# List clips, durations, time ranges, and camera angles without downloading
hudlexporter --list-clips "https://app.hudl.com/watch/team/.../analyze?v=..."

# Export a full video or all clips from a playlist
hudlexporter "https://www.hudl.com/video/..."

# Export specific clips (1-based indices and ranges)
hudlexporter --clips 1,3-5 -P ~/Movies/Hudl "https://app.hudl.com/watch/..."

# Export a specific camera angle (or "all" angles)
hudlexporter --clips 1 --angle Left -o "Goal_Left.mp4" "https://app.hudl.com/watch/..."

# Export selected clips and losslessly merge into a single MP4
hudlexporter --clips 1,3-5 --merge -o "Highlights.mp4" "https://app.hudl.com/watch/..."

# Clear saved Hudl session
hudlexporter logout
```

### CLI Reference

Flags can be placed **before or after** the URL.

| Flag | Description |
|---|---|
| `-o, --output TEMPLATE` | Output filename or template (`%(title)s`, `%(clip_title)s`, `%(clip_number)03d`, `%(angle)s`, `%(id)s`, `%(ext)s`) |
| `-P, --paths DIR` | Output directory (default: current directory) |
| `--list-clips` | Print discovered clips, durations, ranges, and camera angles without downloading |
| `--clips SPEC` | 1-based clip selector: `"1"`, `"1,3-5"`, `"2-"`, `"-4"`, `"all"` |
| `--angle NAME` | Camera angle name (case-insensitive, e.g., `Tactical`, `Left`, `Center`, `Right`) or `all` |
| `--merge` | Losslessly concatenate multiple selected clips into a single MP4 |
| `--keep-parts` | Retain individual clip files alongside the merged MP4 |
| `-q, --quality LEVEL` | HLS variant selector: `best` (default), `1080p`, `720p`, `480p`, `worst` |
| `--force`, `--overwrite` | Overwrite existing output files |
| `--browser PATH` | Override Chromium-based browser binary path (or set `HUDLEXPORTER_BROWSER`) |
| `--show-browser` | Run extraction in a visible browser window |
| `--no-color` | Disable colored output (also automatically disabled when piped or when `NO_COLOR=1`) |
| `--timeout SECS` | Page/network extraction timeout in seconds (default: `25`) |
| `--debug-dump` | Write redacted `debug-extract.json` for inspecting Hudl API payloads |
| `-v, --verbose` | Print detailed extraction and download diagnostics |

---

## Automated Security Maintenance & Releases

This repository maintains itself via GitHub Actions:

```mermaid
flowchart LR
    Daily["Daily Cron (06:00 UTC)<br/>+ Dependabot"] --> Scan["govulncheck ./...<br/>+ Trivy Container CVE Scan<br/>+ Go Toolchain Check"]
    Scan -->|Vulnerability / Go or OS Patch| Fix["Update go.mod / rebuild Alpine<br/>+ vet + test -race + cross-build"]
    Fix --> PR["Open fix(deps)/fix(docker) PR<br/>(or Issue if unpatchable)"]
    PR -->|Human Merge| RP["Release Please<br/>SemVer Bump + CHANGELOG.md"]
    RP --> Rel["Build CLI Archives + Multi-Arch Docker<br/>+ SHA-256 + SBOM + Attestations"]
    Rel --> Brew["Auto-update Formula/hudlexporter.rb<br/>& ghcr.io/morellonet/hudlexporter:latest"]
```

- **CI ([ci.yml](.github/workflows/ci.yml)):** Runs `go vet`, `go test -race`, `govulncheck`, cross-builds (`darwin/arm64`, `linux/amd64`, `linux/arm64`, `windows/amd64`, `windows/arm64`), Homebrew formula validation (`ruby -c`), and builds/smoke-tests the hardened `read_only` Docker image + `compose.yaml`.
- **Daily Security Maintenance ([security-maintenance.yml](.github/workflows/security-maintenance.yml)):** Runs `govulncheck`, checks `go.dev/dl`, and runs **Trivy** against `ghcr.io/morellonet/hudlexporter:latest` daily. When fixable Go, Alpine, Chromium, or `ffmpeg` CVEs are detected, it verifies the patched build and opens a `fix(deps)` or `fix(docker)` PR automatically.
- **Versioning, Releases, Homebrew & Docker ([release.yml](.github/workflows/release.yml)):** Uses [Release Please](https://github.com/googleapis/release-please) with Conventional Commits to update [`CHANGELOG.md`](CHANGELOG.md), bump SemVer, publish CLI archives + `compose.yaml` + attestations, update [`Formula/hudlexporter.rb`](Formula/hudlexporter.rb), and push multi-arch `linux/amd64,linux/arm64` images to `ghcr.io/morellonet/hudlexporter`.

---

## Development

```bash
make test         # Run unit tests
make vet          # Run go vet
make build        # Build ./bin/hudlexporter
make release-all  # Cross-compile macOS, Linux, and Windows binaries into ./dist/
```

> **Note:** `hudlexporter` only accesses non-DRM streams that your signed-in Hudl account is authorized to view. Users are responsible for complying with Hudl's Terms of Service and applicable team/league policies.
