#!/usr/bin/env bash
set -euo pipefail

if [ "$#" -ne 2 ]; then
  echo "Usage: $0 <version-without-v> <checksums.txt>" >&2
  exit 1
fi

VERSION="$1"
CHECKSUMS="$2"
TAG="v${VERSION}"

lookup_sha() {
  local filename="$1"
  local sha
  sha=$(awk -v f="$filename" '$2 == f {print $1; exit}' "$CHECKSUMS")
  if [ -z "$sha" ]; then
    echo "Error: checksum for ${filename} not found in ${CHECKSUMS}" >&2
    exit 1
  fi
  echo "$sha"
}

SHA_DARWIN_ARM64=$(lookup_sha "hudlexporter_${VERSION}_darwin_arm64.tar.gz")
SHA_DARWIN_AMD64=$(lookup_sha "hudlexporter_${VERSION}_darwin_amd64.tar.gz")
SHA_LINUX_ARM64=$(lookup_sha "hudlexporter_${VERSION}_linux_arm64.tar.gz")
SHA_LINUX_AMD64=$(lookup_sha "hudlexporter_${VERSION}_linux_amd64.tar.gz")

mkdir -p Formula
cat <<EOF > Formula/hudlexporter.rb
class Hudlexporter < Formula
  desc "yt-dlp-style CLI for exporting full games, camera angles, and clips from Hudl"
  homepage "https://github.com/morellonet/hudlexporter"
  version "${VERSION}"
  license "MIT"

  depends_on "ffmpeg"

  on_macos do
    if Hardware::CPU.arm?
      url "https://github.com/morellonet/hudlexporter/releases/download/${TAG}/hudlexporter_${VERSION}_darwin_arm64.tar.gz"
      sha256 "${SHA_DARWIN_ARM64}"
    else
      url "https://github.com/morellonet/hudlexporter/releases/download/${TAG}/hudlexporter_${VERSION}_darwin_amd64.tar.gz"
      sha256 "${SHA_DARWIN_AMD64}"
    end
  end

  on_linux do
    if Hardware::CPU.arm?
      url "https://github.com/morellonet/hudlexporter/releases/download/${TAG}/hudlexporter_${VERSION}_linux_arm64.tar.gz"
      sha256 "${SHA_LINUX_ARM64}"
    else
      url "https://github.com/morellonet/hudlexporter/releases/download/${TAG}/hudlexporter_${VERSION}_linux_amd64.tar.gz"
      sha256 "${SHA_LINUX_AMD64}"
    end
  end

  def install
    bin.install "hudlexporter"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/hudlexporter --version")
  end
end
EOF

if command -v ruby >/dev/null 2>&1; then
  ruby -c Formula/hudlexporter.rb
fi

echo "Updated Formula/hudlexporter.rb for v${VERSION}"
