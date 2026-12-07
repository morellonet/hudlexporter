class Hudlexporter < Formula
  desc "yt-dlp-style CLI for exporting full games, camera angles, and clips from Hudl"
  homepage "https://github.com/morellonet/hudlexporter"
  version "0.1.3"
  license "MIT"

  depends_on "ffmpeg"

  on_macos do
    depends_on arch: :arm64
    url "https://github.com/morellonet/hudlexporter/releases/download/v0.1.3/hudlexporter_0.1.3_darwin_arm64.tar.gz"
    sha256 "35aa89d02685788535cc61ca5a8df7271d23b9cf5abc3f414fb01f0acf5620b4"
  end

  on_linux do
    if Hardware::CPU.arm?
      url "https://github.com/morellonet/hudlexporter/releases/download/v0.1.3/hudlexporter_0.1.3_linux_arm64.tar.gz"
      sha256 "59a94241e3205353d029400c18e74f71c2759fb7b1a5e8cd97e9cb503ffb8855"
    else
      url "https://github.com/morellonet/hudlexporter/releases/download/v0.1.3/hudlexporter_0.1.3_linux_amd64.tar.gz"
      sha256 "5b145c77fd1f5f30a73eb18562e6fadce9e8455a126591e4266c493d30443f15"
    end
  end

  def install
    bin.install "hudlexporter"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/hudlexporter --version")
  end
end
