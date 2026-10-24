{
  description = "tethux development and bare-metal CI test hosts";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
    disko = {
      url = "github:nix-community/disko";
      inputs.nixpkgs.follows = "nixpkgs";
    };
  };

  outputs =
    {
      self,
      nixpkgs,
      flake-utils,
      disko,
      ...
    }:
    let
      system = "x86_64-linux";
      nixosSystem =
        hostModule:
        nixpkgs.lib.nixosSystem {
          inherit system;
          specialArgs = {
            inherit self disko;
          };
          modules = [
            ./nix/modules/base.nix
            ./nix/modules/ci-test-user.nix
            ./nix/modules/containers.nix
            ./nix/modules/fixture-registry.nix
            ./nix/modules/networking-lab.nix
            ./nix/modules/virtualization.nix
            ./nix/modules/tethux-test-host.nix
            hostModule
          ];
        };
      nixosInstallSystem =
        hostModule:
        nixpkgs.lib.nixosSystem {
          inherit system;
          specialArgs = {
            inherit self disko;
          };
          modules = [
            disko.nixosModules.disko
            ./nix/installers/disko-laptop.nix
            ./nix/modules/base.nix
            ./nix/modules/ci-test-user.nix
            ./nix/modules/containers.nix
            ./nix/modules/fixture-registry.nix
            ./nix/modules/networking-lab.nix
            ./nix/modules/virtualization.nix
            ./nix/modules/tethux-test-host.nix
            hostModule
          ];
        };
    in
    {
      nixosConfigurations = {
        test-host-10-0-0-100 = nixosSystem ./nix/hosts/test-host-10-0-0-100.nix;
        test-host-former-10-0-0-12 = nixosSystem ./nix/hosts/test-host-former-10-0-0-12.nix;
        test-host-proxmox-vm-9901 = nixosSystem ./nix/hosts/test-host-proxmox-vm-9901.nix;
        test-host-10-0-0-100-install = nixosInstallSystem ./nix/hosts/test-host-10-0-0-100.nix;
        test-host-former-10-0-0-12-install = nixosInstallSystem ./nix/hosts/test-host-former-10-0-0-12.nix;
        test-host-proxmox-vm-9901-install = nixosInstallSystem ./nix/hosts/test-host-proxmox-vm-9901.nix;
      };
    }
    // flake-utils.lib.eachSystem [ system ] (
      system:
      let
        pkgs = import nixpkgs {
          inherit system;
          config.allowUnfree = true;
        };
        alpineCloudImage = pkgs.fetchurl {
          url = "https://dl-cdn.alpinelinux.org/alpine/v3.24/releases/cloud/generic_alpine-3.24.1-x86_64-bios-tiny-r0.qcow2";
          hash = "sha256-VSXg8d3gVnBunddE9Fq/qUTMTxDkSSL+KinmkFZ5Dso=";
        };
        daggerCLI = pkgs.stdenvNoCC.mkDerivation {
          pname = "dagger";
          version = "0.21.4";
          src = pkgs.fetchurl {
            url = "https://github.com/dagger/dagger/releases/download/v0.21.4/dagger_v0.21.4_linux_amd64.tar.gz";
            hash = "sha256-TbL4B7Z+MWD7EQux4IixTFFllLjShxFKOcmA8khelnI=";
          };
          sourceRoot = ".";
          installPhase = ''
            install -Dm755 dagger "$out/bin/dagger"
          '';
        };
        shitnet = import ./nix/shitnet.nix { inherit pkgs; };
        dynamipsBindings = import ./nix/dynamips.nix { inherit pkgs; };
        goInputs = {
          src = ./.;
          postPatch = ''
            rm -rf vendor
          '';
          vendorHash = "sha256-YbXagPSUDnjIiQ//A0zRVpg8ZtSaueUhCpU+k7W5dec=";
          nativeBuildInputs = [ pkgs.pkg-config ];
          buildInputs = [ pkgs.libpcap pkgs.libvirt pkgs.libelf pkgs.libnsl shitnet dynamipsBindings ];
        };
        tethux = pkgs.buildGoModule (goInputs // {
          pname = "tethux";
          version = "0.0.0";
          subPackages = [ "cmd/tethux" ];
        });
      in
      {
        packages = {
          inherit tethux shitnet dynamipsBindings;
          libvirtFixture = alpineCloudImage;
          default = tethux;
        };

        devShells =
          let
            cgoPcapEnv = {
              # Keep an inherited mise toolchain from overriding the Nix Go compiler.
              shellHook = "unset GOROOT GOTOOLDIR GOBIN";
              CGO_ENABLED = "1";
              CGO_CFLAGS = "-I${pkgs.libpcap}/include";
              CGO_LDFLAGS = "-L${pkgs.lib.getLib pkgs.libpcap}/lib -L${pkgs.lib.getLib pkgs.libelf}/lib -L${pkgs.lib.getLib pkgs.libnsl}/lib -lpcap";
              LD_LIBRARY_PATH = pkgs.lib.makeLibraryPath [ pkgs.libpcap pkgs.libelf pkgs.libnsl ];
            };
            miseTaskTools = with pkgs; [
              buf
              daggerCLI
              go
              gofumpt
              golangci-lint
              gotools
              mise
              ripgrep
              sleek
            ];
          in
          {
            ci = pkgs.mkShell (
              cgoPcapEnv
              // {
                MISE_ENABLE_TOOLS = "";
                packages = miseTaskTools ++ (with pkgs; [
                  shitnet
                  dynamipsBindings
                  bashInteractive
                  docker-client
                  git
                  libelf
                  libnsl
                  libpcap
                  libvirt
                  openssh
                  pkg-config
                  util-linux
                  zstd
                ]);
              }
            );

            integration = pkgs.mkShell (
              cgoPcapEnv
              // {
                MISE_ENABLE_TOOLS = "";
                TETHUX_LIBVIRT_IMAGE = alpineCloudImage;
                packages = miseTaskTools ++ (with pkgs; [
                  bashInteractive
                  shitnet
                  dynamipsBindings
                  bridge-utils
                  containerd
                  curl
                  docker-client
                  git
                  iproute2
                  libelf
                  libnsl
                  libpcap
                  libvirt
                  openssh
                  pkg-config
                  podman
                  procps
                  qemu_kvm
                  runc
                  socat
                  tcpdump
                  xorriso
                ]);
              }
            );

            default = pkgs.mkShell (
              cgoPcapEnv
              // {
                packages = miseTaskTools ++ (with pkgs; [
                  bashInteractive
                  shitnet
                  dynamipsBindings
                  bridge-utils
                  curl
                  dynamips
                  git
                  iproute2
                  libelf
                  libnsl
                  libpcap
                  libvirt
                  nmap
                  pkg-config
                  qemu_kvm
                  socat
                  tcpdump
                ]);
                shellHook = ''
                  export DOCKER_HOST="''${DOCKER_HOST:-unix:///var/run/docker.sock}"
                  export CONTAINER_HOST="''${CONTAINER_HOST:-unix:///run/podman/podman.sock}"
                  export CONTAINERD_ADDRESS="''${CONTAINERD_ADDRESS:-/run/containerd/containerd.sock}"
                '';
              }
            );
          };

        checks = {
          unit = pkgs.buildGoModule (goInputs // {
            pname = "tethux-unit-tests";
            version = "0.0.0";
            buildPhase = ''
              runHook preBuild
              runHook postBuild
            '';
            checkPhase = ''
              runHook preCheck
              go test ./...
              runHook postCheck
            '';
            installPhase = ''
              runHook preInstall
              touch "$out"
              runHook postInstall
            '';
          });

          build = tethux;
        };
      }
    );
}
