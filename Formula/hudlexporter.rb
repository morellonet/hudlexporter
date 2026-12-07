class Hudlexporter < Formula
  desc "yt-dlp-style CLI for exporting full games, camera angles, and clips from Hudl"
  homepage "https://github.com/morellonet/hudlexporter"
  version "0.1.5"
  license "MIT"

  depends_on "ffmpeg"

  on_macos do
    depends_on arch: :arm64
    url "https://github.com/morellonet/hudlexporter/releases/download/v0.1.5/hudlexporter_0.1.5_darwin_arm64.tar.gz"
    sha256 "a99f3fc64345d77c5daae8b84146bad8c86df1651d843ff39bad82a853e20654"
  end

  on_linux do
    if Hardware::CPU.arm?
      url "https://github.com/morellonet/hudlexporter/releases/download/v0.1.5/hudlexporter_0.1.5_linux_arm64.tar.gz"
      sha256 "3815bbc5310339a9f38f1de751baa2380ef8cf43a9d256bd69913a564511e8c7"
    else
      url "https://github.com/morellonet/hudlexporter/releases/download/v0.1.5/hudlexporter_0.1.5_linux_amd64.tar.gz"
      sha256 "b3510b9d09f73c3b5684d0a22fb1e97e1b8dc78a10d76ef28f7a46c7f8c5c4d3"
    end
  end

  def install
    bin.install "hudlexporter"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/hudlexporter --version")
  end
end
