# Changelog

All notable changes to `hudlexporter` are documented in this file.
This project adheres to [Semantic Versioning](https://semver.org/) and updates this changelog automatically via [Release Please](https://github.com/googleapis/release-please).

## [0.1.6](https://github.com/morellonet/hudlexporter/compare/v0.1.5...v0.1.6) (2026-12-07)


### Features

* **web:** add mobile-optimized PWA with VAPID Web Push alerts and native iOS/Android saving ([83c0719](https://github.com/morellonet/hudlexporter/commit/83c0719f814bb96bfb861aaa068a78887f5cfcba)), closes [#9](https://github.com/morellonet/hudlexporter/issues/9)

## [0.1.5](https://github.com/morellonet/hudlexporter/compare/v0.1.4...v0.1.5) (2026-12-07)


### Code Refactoring

* **auth:** simplify users.txt format by removing unused rw/ro role column ([9e52c6a](https://github.com/morellonet/hudlexporter/commit/9e52c6abb50a0974cc64db78abed2653952df811))

## [0.1.4](https://github.com/morellonet/hudlexporter/compare/v0.1.3...v0.1.4) (2026-12-07)


### Features

* **web:** add Open Graph and X/Twitter social sharing card with 1200x630 visual and tests ([0dc90df](https://github.com/morellonet/hudlexporter/commit/0dc90dfddfa936ec83459fad008fc3ae5b9e3202))

## [0.1.3](https://github.com/morellonet/hudlexporter/compare/v0.1.2...v0.1.3) (2026-12-07)


### Bug Fixes & Security Updates

* **web:** map DOM keys to true Windows VK codes so punctuation types in Hudl login ([c89a4d1](https://github.com/morellonet/hudlexporter/commit/c89a4d1aa2f2d094c4fee43afa5bc1b2c35463f8))

## [0.1.2](https://github.com/morellonet/hudlexporter/compare/v0.1.1...v0.1.2) (2026-12-07)


### Features

* **web:** adopt Hudl-inspired light theme and update README web screencast ([ac688f9](https://github.com/morellonet/hudlexporter/commit/ac688f969550ae604db427bd1770dbffc6633d3b))

## [0.1.1](https://github.com/morellonet/hudlexporter/compare/v0.1.0...v0.1.1) (2026-12-06)


### Features

* add colorized terminal UI with progress bars and automated Homebrew packaging ([88498ab](https://github.com/morellonet/hudlexporter/commit/88498abfc833c4e71fe182fabe573f4b51732ebc))
* add hardened Docker web app with Google OAuth, users.txt auth, and ARM-only macOS builds ([bed9a22](https://github.com/morellonet/hudlexporter/commit/bed9a22b3a622f0f2274ec0f88f352fdde903ad3))
* **web:** optimize HTML5 load speed, mobile portrait/landscape UX, and add GitHub link ([9aaf0bf](https://github.com/morellonet/hudlexporter/commit/9aaf0bf5e7f6135f6d03ed5434d380e8df5bc165))


### Bug Fixes & Security Updates

* **auth:** fail closed on users.txt stat errors and fix CI config dir ownership ([fd1c354](https://github.com/morellonet/hudlexporter/commit/fd1c354158ecea63abe43911f8dfbd514d78da6a))
* **ci:** use sudo when cleaning chowned temp dirs in Docker smoke test ([70afec2](https://github.com/morellonet/hudlexporter/commit/70afec2f8f6b93f142f7e7139a235248db687d5f))
* **release:** publish stable latest binary aliases and add quick start guide ([968a3ae](https://github.com/morellonet/hudlexporter/commit/968a3aee9602cc103f6c795ecef119936870fd38))
* **windows:** handle existing-file overwrites and normalize ffmpeg concat paths ([3e4cdea](https://github.com/morellonet/hudlexporter/commit/3e4cdead10a6d7bba889b151c1b165ef069ec240))

## [0.1.0](https://github.com/morellonet/hudlexporter/releases/tag/v0.1.0) (2026-12-06)

### Features

* Initial cross-platform Go CLI (`macOS`, `Linux`, `Windows`) with `yt-dlp`-style UX
* One-time interactive browser authentication for Hudl / Auth0 (`identity.hudl.com`) using a persistent Chromium profile (`login`, `logout`, `status --verify`)
* Automatic detection of system Chromium-based browsers (Chrome, Brave, Edge, Arc, Chromium, Vivaldi) and `ffmpeg`
* CDP network interception and Hudl GraphQL (`playlistsByIds` / `videosByIds`) parser supporting clip time ranges (`startTimeMs`/`endTimeMs`) and multi-angle streams (`--angle`)
* Fast lossless HLS clip extraction via `ffmpeg` input-side seeking (`-ss`/`-t`/`-c copy`), quality selection (`--quality`), and lossless clip concatenation (`--merge`)
* Flexible `yt-dlp`-style output templates (`-o`, `-P`), clip range selection (`--list-clips`, `--clips`), and redacted diagnostic dumps (`--debug-dump`)
