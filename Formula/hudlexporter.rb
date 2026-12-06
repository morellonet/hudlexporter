class Hudlexporter < Formula
  desc "yt-dlp-style CLI for exporting full games, camera angles, and clips from Hudl"
  homepage "https://github.com/morellonet/hudlexporter"
  version "0.1.1"
  license "MIT"

  depends_on "ffmpeg"

  on_macos do
    depends_on arch: :arm64
    url "https://github.com/morellonet/hudlexporter/releases/download/v0.1.1/hudlexporter_0.1.1_darwin_arm64.tar.gz"
    sha256 "52ce875734af66ff69d76e4d9128d409b4deee179e40ccf5088b7d74d2693d4c"
  end

  on_linux do
    if Hardware::CPU.arm?
      url "https://github.com/morellonet/hudlexporter/releases/download/v0.1.1/hudlexporter_0.1.1_linux_arm64.tar.gz"
      sha256 "6fe1616b56b0a52197a6a633cb1f2dac288405528793a8b8493d7e46745dda58"
    else
      url "https://github.com/morellonet/hudlexporter/releases/download/v0.1.1/hudlexporter_0.1.1_linux_amd64.tar.gz"
      sha256 "dde1a303750008fdfda179e2a4ecf711cdb4400ebaf0a7f399c07f4620590161"
    end
  end

  def install
    bin.install "hudlexporter"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/hudlexporter --version")
  end
end
