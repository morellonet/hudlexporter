class Hudlexporter < Formula
  desc "yt-dlp-style CLI for exporting full games, camera angles, and clips from Hudl"
  homepage "https://github.com/morellonet/hudlexporter"
  version "0.1.2"
  license "MIT"

  depends_on "ffmpeg"

  on_macos do
    depends_on arch: :arm64
    url "https://github.com/morellonet/hudlexporter/releases/download/v0.1.2/hudlexporter_0.1.2_darwin_arm64.tar.gz"
    sha256 "ebcfc196dbdd17d028f198b9322ffcb0bfe14e1243a99277ec4fb99bd6ebecd9"
  end

  on_linux do
    if Hardware::CPU.arm?
      url "https://github.com/morellonet/hudlexporter/releases/download/v0.1.2/hudlexporter_0.1.2_linux_arm64.tar.gz"
      sha256 "4003e6abd5484610f8acf923aeb136de01d270e5af939e85e2e8851e318f6f1f"
    else
      url "https://github.com/morellonet/hudlexporter/releases/download/v0.1.2/hudlexporter_0.1.2_linux_amd64.tar.gz"
      sha256 "e75339f471716f5d71792c8d36ed440babcd249c2ee4ce34c633f5522baabfce"
    end
  end

  def install
    bin.install "hudlexporter"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/hudlexporter --version")
  end
end
