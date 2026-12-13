{ pkgs, ... }:

let
  go1275 = pkgs.go_1_27.overrideAttrs {
    version = "1.27.5";
    src = pkgs.fetchurl {
      url = "https://go.dev/dl/go1.27.5.src.tar.gz";
      hash = "sha256-cri6xmlmaxpycG8HA7q/iTbzFhg6/UzcR5rbKlmzR3k=";
    };
  };
  nodeSlim = pkgs.nodejs-slim_26.overrideAttrs (old: {
    version = "26.15.0";
    src = pkgs.fetchurl {
      url = "https://nodejs.org/dist/v26.15.0/node-v26.15.0.tar.xz";
      hash = "sha256-tB5/ui1+yyXTphVbtqQwgCOsHfeD4FrgeNPiQ0AjX0s=";
    };
    # Node 26.15 includes the gtest fix and the libuv test, but not the C++ fix.
    patches = pkgs.lib.concatMap (patch:
      if baseNameOf patch == "gtest-integration-fix.patch" then [ ]
      else if baseNameOf patch == "fix-libuv-1.53-support.patch" then [
        (builtins.toFile "fix-libuv-1.53-support.patch" (
          builtins.head (pkgs.lib.splitString "diff --git a/test/" (builtins.readFile patch))
        ))
      ]
      else [ patch ]
    ) old.patches;
  });
  pnpm12290 = (pkgs.pnpm_12.override {
    version = "12.29.0";
    srcHash = "sha256-GreiM4BOUwhrc27c1GBM+zoJFLFI3O3w1jEZiP6S5g0=";
    cargoHash = "sha256-eNb1BbI4lKJxiL3+l1J6AfVy+mkXVFdfrCLK2P07nTo=";
    # This release already includes newer webpki updates than the 12.9.0 patch.
    cargoPatches = [ ];
    nodejs-slim = nodeSlim;
  }).overrideAttrs (old: {
    buildInputs = old.buildInputs ++ [ pkgs.zstd ];
  });
  # Upstream binaries until nixpkgs has the required Haskell dependencies.
  inherit (pkgs.stdenv.hostPlatform) system isDarwin isAarch64 parsed;
  hadolintPlatform = "${if isDarwin then "macos" else "linux"}-${if isAarch64 then "arm64" else "x86_64"}";
  shellcheckHash = {
    aarch64-darwin = "sha256-TqnOaD6yozUPuHlAFhsMLBXl2Y3/P0EIYEAcnJZkwRo=";
    aarch64-linux = "sha256-zh2Fg6WIwQZa/GgI7i2AdG1GMigyMoHmJTALPF3zVJE=";
    x86_64-linux = "sha256-KIJ5cNQWb1gykYKgWT9QbqVLQONPGEFP9DOSuv+dx1Q=";
  }.${system} or null;
  hadolintHash = {
    aarch64-darwin = "sha256-nARTm9DrYwawe7QkMQE93CCZ89PiNjRJ3xFwkAjWFxI=";
    aarch64-linux = "sha256-FFbedn7/HN1Wakovc9YA+Y2fevfgECEt6YtAoC4CgC4=";
    x86_64-linux = "sha256-ph052W5lZ/gAZql483N0EWOS665wJPHgkTDrHJZAIkQ=";
  }.${system} or null;
in
{
  packages = with pkgs; [
    go1275
    (gopls.overrideAttrs (old: {
      version = "0.25.0";
      src = old.src.override { hash = "sha256-z6QXubvItVIIdcr6giC+LQyH6mNJ91NeBbefydFjM9w="; };
      vendorHash = "sha256-fPnB0e+WJRNpL3ue7tbMFwqT3tMOzISfxFurx3yUGUw=";
    }))
    (golangci-lint.overrideAttrs (old: {
      version = "2.16.0";
      src = old.src.override { hash = "sha256-MV8BIrJuQ+mmWYJtqPtbE9uoAO6L2aWWUa3YtKSJMRs="; };
      vendorHash = "sha256-WOcX/P3RmGvyDFk7kNF/AcBGQSQRkE+CyCcqaFGNUgc=";
    }))
    (nodejs_26.override { nodejs-slim = nodeSlim; })
    pnpm12290
    ((ffmpeg.override {
      version = "9.1";
      source = fetchurl {
        url = "https://ffmpeg.org/releases/ffmpeg-9.1.tar.xz";
        hash = "sha256-Gk05SuY9GQpSbNBS60QVwVa1xeLfN++rQafeC4/eJDM=";
      };
    }).overrideAttrs (old: {
      # FFmpeg 9.1 dropped the OpenGL option and includes the OpenAPV fix.
      configureFlags = lib.remove "--disable-opengl" old.configureFlags;
      patches = builtins.filter (p: (p.name or "") != "openapv-1.1-compat.patch") old.patches;
    }))
    (if shellcheckHash == null then shellcheck else stdenvNoCC.mkDerivation rec {
      pname = "shellcheck";
      version = "0.12.0";
      src = fetchurl {
        url = "https://github.com/koalaman/shellcheck/releases/download/v${version}/shellcheck-v${version}.${parsed.kernel.name}.${parsed.cpu.name}.tar.xz";
        hash = shellcheckHash;
      };
      dontFixup = true;
      installPhase = ''
        install -Dm755 shellcheck "$out/bin/shellcheck"
        install -Dm644 shellcheck.1 "$out/share/man/man1/shellcheck.1"
      '';
    })
    (shfmt.overrideAttrs (old: {
      version = "3.15.0";
      src = old.src.override { hash = "sha256-MQthzEJmsdzv3zfUR5CqG800uwvw0Ihvpnoeoq1eJw4="; };
      vendorHash = "sha256-ST6qziylJMlZml+Hv6sJSOZIqtYXEHKJcKih/SDJvB4=";
    }))
    (if hadolintHash == null then hadolint else stdenvNoCC.mkDerivation rec {
      pname = "hadolint";
      version = "2.16.1";
      src = fetchurl {
        url = "https://github.com/hadolint/hadolint/releases/download/v${version}/hadolint-${hadolintPlatform}";
        hash = hadolintHash;
      };
      dontUnpack = true;
      dontFixup = true;
      installPhase = ''install -Dm755 "$src" "$out/bin/hadolint"'';
    })
  ];
}
