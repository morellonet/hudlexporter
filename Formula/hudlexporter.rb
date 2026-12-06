class Hudlexporter < Formula
  desc "yt-dlp-style CLI for exporting full games, camera angles, and clips from Hudl"
  homepage "https://github.com/morellonet/hudlexporter"
  version "0.1.0"
  license "MIT"

  depends_on "ffmpeg"

  on_macos do
    if Hardware::CPU.arm?
      url "https://github.com/morellonet/hudlexporter/releases/download/v0.1.0/hudlexporter_0.1.0_darwin_arm64.tar.gz"
      sha256 "2f91d63c294ff95088ca79738dbe855bbe1d4c2f5bd33e89cee189b5f40b7978"
    else
      url "https://github.com/morellonet/hudlexporter/releases/download/v0.1.0/hudlexporter_0.1.0_darwin_amd64.tar.gz"
      sha256 "f854d5b123d9a177166276664f0c0e17016b40fca4fdc052160e8db843236ccf"
    end
  end

  on_linux do
    if Hardware::CPU.arm?
      url "https://github.com/morellonet/hudlexporter/releases/download/v0.1.0/hudlexporter_0.1.0_linux_arm64.tar.gz"
      sha256 "5e17b94ad15f9d91249dd0b155ce6397a190dd7320ea5304085ee396d057e04d"
    else
      url "https://github.com/morellonet/hudlexporter/releases/download/v0.1.0/hudlexporter_0.1.0_linux_amd64.tar.gz"
      sha256 "b99463b2ed2e71a4d70b30ac753ea4d5e9f156f82483a7497086f35c5d424c5f"
    end
  end

  def install
    bin.install "hudlexporter"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/hudlexporter --version")
  end
end
