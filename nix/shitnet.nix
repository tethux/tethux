{ pkgs }:
pkgs.stdenv.mkDerivation {
  pname = "shitnet";
  version = "0.0.4-0.20261024192305-394f7db78a86";
  src = pkgs.fetchurl {
    name = "shitnet-394f7db7.tar.gz";
    url = "https://codeload.github.com/tethux/shitnet/tar.gz/394f7db78a867975e06f7440b3c5af30ba643101";
    hash = "sha256-jCjoasKRG5V7xc6697tfjVhqTh5w8mbUCjrJJC+hwnc=";
  };
  nativeBuildInputs = [ pkgs.xmake pkgs.clang pkgs.clang-tools ];
  configurePhase = ''
    runHook preConfigure
    export XMAKE_ROOT=y
    export XMAKE_CONFIGDIR="$TMPDIR/xmake"
    # The module scanner invokes Clang directly and needs its wrapper's include flags.
    task_cxx_flags="$(cat ${pkgs.clang}/nix-support/libcxx-cxxflags ${pkgs.clang}/nix-support/libc-cflags ${pkgs.clang}/nix-support/cc-cflags | sed 's/-cxx-isystem /-isystem/g; s/-idirafter /-idirafter/g')"
    xmake f -m release --cxxflags="$task_cxx_flags" -y
    runHook postConfigure
  '';
  buildPhase = ''
    runHook preBuild
    xmake build -j "$NIX_BUILD_CORES" -y shitnet
    runHook postBuild
  '';
  installPhase = ''
    runHook preInstall
    xmake install -o "$out" shitnet
    runHook postInstall
  '';
}
