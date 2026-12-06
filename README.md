# hudlexporter

[![CI](https://github.com/morellonet/hudlexporter/actions/workflows/ci.yml/badge.svg)](https://github.com/morellonet/hudlexporter/actions/workflows/ci.yml)
[![Daily Security Maintenance](https://github.com/morellonet/hudlexporter/actions/workflows/security-maintenance.yml/badge.svg)](https://github.com/morellonet/hudlexporter/actions/workflows/security-maintenance.yml)
[![Release](https://github.com/morellonet/hudlexporter/actions/workflows/release.yml/badge.svg)](https://github.com/morellonet/hudlexporter/actions/workflows/release.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

A single-binary, cross-platform Go CLI with `yt-dlp`-style ergonomics for exporting full games, multi-angle recordings, and time-sliced playlist clips from Hudl.

Latest release: [**v0.1.0**](https://github.com/morellonet/hudlexporter/releases/latest) <!-- x-release-please-version -->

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

*(Without Homebrew, download the latest binary directly after installing `ffmpeg`:)*

```bash
arch=$(uname -m | sed 's/x86_64/amd64/'); curl -fsSL "https://github.com/morellonet/hudlexporter/releases/latest/download/hudlexporter-darwin-${arch}.tar.gz" | tar -xz hudlexporter && chmod +x hudlexporter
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
| macOS | Intel (`amd64`) | [`hudlexporter-darwin-amd64.tar.gz`](https://github.com/morellonet/hudlexporter/releases/latest/download/hudlexporter-darwin-amd64.tar.gz) |
| Linux | x86_64 (`amd64`) | [`hudlexporter-linux-amd64.tar.gz`](https://github.com/morellonet/hudlexporter/releases/latest/download/hudlexporter-linux-amd64.tar.gz) |
| Linux | ARM64 (`arm64`) | [`hudlexporter-linux-arm64.tar.gz`](https://github.com/morellonet/hudlexporter/releases/latest/download/hudlexporter-linux-arm64.tar.gz) |
| Windows | x86_64 (`amd64`) | [`hudlexporter-windows-amd64.zip`](https://github.com/morellonet/hudlexporter/releases/latest/download/hudlexporter-windows-amd64.zip) |
| Windows | ARM64 (`arm64`) | [`hudlexporter-windows-arm64.zip`](https://github.com/morellonet/hudlexporter/releases/latest/download/hudlexporter-windows-arm64.zip) |

Versioned archives (`hudlexporter_<version>_<os>_<arch>.*`), `checksums.txt` (SHA-256), and GitHub Artifact Build Provenance Attestations are attached to every release.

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
    Daily["Daily Cron (06:00 UTC)<br/>+ Dependabot"] --> Scan["govulncheck ./...<br/>+ Go Toolchain Check"]
    Scan -->|Vulnerability / Go Patch| Fix["Update go.mod/go.sum<br/>+ vet + test -race + 6-arch build"]
    Fix --> PR["Open fix(deps) PR<br/>(or Issue if unpatchable)"]
    PR -->|Human Merge| RP["Release Please<br/>SemVer Bump + CHANGELOG.md"]
    RP --> Rel["Build 6 OS/Arch Archives<br/>+ SHA-256 + Attestations<br/>-> GitHub Release"]
    Rel --> Brew["Auto-update Formula/hudlexporter.rb<br/>(brew update && brew upgrade)"]
```

- **CI ([ci.yml](.github/workflows/ci.yml)):** Runs `go vet`, `go test -race`, `govulncheck`, 6-target cross-builds on Linux, macOS, and Windows, and Homebrew formula syntax validation (`ruby -c`) for every PR and push to `main`.
- **Daily Security Maintenance ([security-maintenance.yml](.github/workflows/security-maintenance.yml)):** Runs `govulncheck` and checks `go.dev/dl` daily. When a reachable vulnerability or Go security patch is detected, it upgrades dependencies/toolchain, verifies tests and cross-builds, and opens a `fix(deps)` PR (or opens a `security` issue if no upstream patch exists yet).
- **Versioning, Releases & Homebrew ([release.yml](.github/workflows/release.yml)):** Uses [Release Please](https://github.com/googleapis/release-please) with Conventional Commits to update [`CHANGELOG.md`](CHANGELOG.md), bump SemVer, tag releases, publish signed/attested binaries for macOS, Linux, and Windows, and automatically update [`Formula/hudlexporter.rb`](Formula/hudlexporter.rb) with the new version and SHA-256 checksums so `brew update && brew upgrade hudlexporter` always delivers the latest release.

---

## Development

```bash
make test         # Run unit tests
make vet          # Run go vet
make build        # Build ./bin/hudlexporter
make release-all  # Cross-compile macOS, Linux, and Windows binaries into ./dist/
```

> **Note:** `hudlexporter` only accesses non-DRM streams that your signed-in Hudl account is authorized to view. Users are responsible for complying with Hudl's Terms of Service and applicable team/league policies.
