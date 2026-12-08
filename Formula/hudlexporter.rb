class Hudlexporter < Formula
  desc "yt-dlp-style CLI for exporting full games, camera angles, and clips from Hudl"
  homepage "https://github.com/morellonet/hudlexporter"
  version "0.1.6"
  license "MIT"

  depends_on "ffmpeg"

  on_macos do
    depends_on arch: :arm64
    url "https://github.com/morellonet/hudlexporter/releases/download/v0.1.6/hudlexporter_0.1.6_darwin_arm64.tar.gz"
    sha256 "bf7af1052754a20f8691f38e916e5e284efb41afc520d065e9ee4919d64ec7cf"
  end

  on_linux do
    if Hardware::CPU.arm?
      url "https://github.com/morellonet/hudlexporter/releases/download/v0.1.6/hudlexporter_0.1.6_linux_arm64.tar.gz"
      sha256 "cfc52553801674234af9808a6953cdf3d01ca693657f4164a5358677374a0b7d"
    else
      url "https://github.com/morellonet/hudlexporter/releases/download/v0.1.6/hudlexporter_0.1.6_linux_amd64.tar.gz"
      sha256 "afa93686026d7d88bb192ac977e03689eee65b40b56da047e73cb9c5d9cdbf58"
    end
  end

  def install
    bin.install "hudlexporter"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/hudlexporter --version")
  end
end
