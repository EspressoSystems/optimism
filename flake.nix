{
  # Dev shell for building and testing the monorepo locally without mise:
  #
  #   nix develop            # or: nix develop -c <cmd>
  #
  # Notes:
  # - In a git repo, flakes only see tracked files — `git add flake.nix flake.lock`
  #   is required for `nix develop` to work.
  # - forge is pinned to the official release binaries, at the version mise.toml pins for CI.
  # - forge downloads the solc versions resolved from foundry.toml on first build
  #   (needs network).
  # - rustup installs the toolchains that rust/rust-toolchain.toml and rust/justfile ask for.
  description = "Toolchain for the Optimism monorepo";

  inputs = {
    # Pinned nixpkgs-unstable (2026-12): go 1.26.12, just 1.59.0, gotestsum 1.13.0.
    # mise.toml pins go 1.26.10; go 1.26.12 satisfies the go.mod toolchain directive.
    nixpkgs.url = "github:NixOS/nixpkgs/1e69be93f90631933f1b6cb823bc985c152d2575";
  };

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" "aarch64-darwin" ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});

      # Official foundry release binaries. The alpine builds are static musl
      # binaries, so they run unpatched from the nix store on any Linux.
      foundryVersion = "1.10.1";
      foundryAssets = {
        x86_64-linux = { asset = "alpine_amd64"; hash = "sha256-K3KzxjqWjepqaqqClwMer9j55ticeTuCFJ5nWDo5ueY="; };
        aarch64-linux = { asset = "alpine_arm64"; hash = "sha256-ag87N7oNpUoDlsb23Jfoz8k8+JhwOfCDZ2V6Bb8uBgI="; };
        aarch64-darwin = { asset = "darwin_arm64"; hash = "sha256-ybejQcZLxwfWGwIPIjcAYGQKkExuhDJIgbP5+0NLn4g="; };
      };
      foundryFor = pkgs:
        let a = foundryAssets.${pkgs.stdenv.hostPlatform.system};
        in pkgs.stdenvNoCC.mkDerivation {
          pname = "foundry-bin";
          version = foundryVersion;
          src = pkgs.fetchurl {
            url = "https://github.com/foundry-rs/foundry/releases/download/v${foundryVersion}/foundry_v${foundryVersion}_${a.asset}.tar.gz";
            hash = a.hash;
          };
          sourceRoot = ".";
          dontBuild = true;
          installPhase = ''
            mkdir -p $out/bin
            install -m755 forge cast anvil chisel $out/bin/
          '';
        };
    in
    {
      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages = with pkgs; [
            go_1_26
            just
            (foundryFor pkgs)
            gotestsum
            git
            golangci-lint
            jq
            yq-go
            python312
            # Rust, and what its native dependencies need
            rustup
            cargo-nextest
            cmake
            openssl
            pkg-config
            protobuf
          ];
          # bindgen loads libclang at build time.
          LIBCLANG_PATH = "${pkgs.lib.getLib pkgs.libclang}/lib";
          # Fortify needs optimizations, so it breaks cgo and native builds that use -O0.
          hardeningDisable = [ "fortify" ];
        };
      });
    };
}
