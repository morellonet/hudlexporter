class Hudlexporter < Formula
  desc "yt-dlp-style CLI for exporting full games, camera angles, and clips from Hudl"
  homepage "https://github.com/morellonet/hudlexporter"
  version "0.1.4"
  license "MIT"

  depends_on "ffmpeg"

  on_macos do
    depends_on arch: :arm64
    url "https://github.com/morellonet/hudlexporter/releases/download/v0.1.4/hudlexporter_0.1.4_darwin_arm64.tar.gz"
    sha256 "f8e5c4c81002e756032a3c27094cba734ae62bdd2af2a24d3c1237a94ccc0669"
  end

  on_linux do
    if Hardware::CPU.arm?
      url "https://github.com/morellonet/hudlexporter/releases/download/v0.1.4/hudlexporter_0.1.4_linux_arm64.tar.gz"
      sha256 "dcef9052c19b8bd1f73d4c6470aa5357bd1b44e67d8f53afc831fad8fcb1358a"
    else
      url "https://github.com/morellonet/hudlexporter/releases/download/v0.1.4/hudlexporter_0.1.4_linux_amd64.tar.gz"
      sha256 "59fd9182cbc37c2838646d69f499e0e3bdae480dd1c733024db0fdbe77ed2640"
    end
  end

  def install
    bin.install "hudlexporter"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/hudlexporter --version")
  end
end
