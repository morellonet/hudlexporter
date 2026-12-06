# Changelog

All notable changes to `hudlexporter` are documented in this file.
This project adheres to [Semantic Versioning](https://semver.org/) and updates this changelog automatically via [Release Please](https://github.com/googleapis/release-please).

## [0.1.0](https://github.com/morellonet/hudlexporter/releases/tag/v0.1.0) (2026-12-06)

### Features

* Initial cross-platform Go CLI (`macOS`, `Linux`, `Windows`) with `yt-dlp`-style UX
* One-time interactive browser authentication for Hudl / Auth0 (`identity.hudl.com`) using a persistent Chromium profile (`login`, `logout`, `status --verify`)
* Automatic detection of system Chromium-based browsers (Chrome, Brave, Edge, Arc, Chromium, Vivaldi) and `ffmpeg`
* CDP network interception and Hudl GraphQL (`playlistsByIds` / `videosByIds`) parser supporting clip time ranges (`startTimeMs`/`endTimeMs`) and multi-angle streams (`--angle`)
* Fast lossless HLS clip extraction via `ffmpeg` input-side seeking (`-ss`/`-t`/`-c copy`), quality selection (`--quality`), and lossless clip concatenation (`--merge`)
* Flexible `yt-dlp`-style output templates (`-o`, `-P`), clip range selection (`--list-clips`, `--clips`), and redacted diagnostic dumps (`--debug-dump`)
