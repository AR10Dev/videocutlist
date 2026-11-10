{ pkgs, ... }:

let
  go1273 = pkgs.go_1_27.overrideAttrs (final: previous: {
    version = "1.27.3";
    src = pkgs.fetchurl {
      url = "https://go.dev/dl/go1.27.3.src.tar.gz";
      hash = "sha256-bndJA1zzYPBrJXXRYup535/ajvZxiJ5cN1+OUHd/Jrs=";
    };
  });
  pnpm12180 = pkgs.pnpm_12.override {
    version = "12.18.0";
    srcHash = "sha256-4mN9hcQVZcOU8A7pU4FTRR+m6U1NJHKSs/AY+drZD3w=";
    cargoHash = "sha256-zz3ypFc8XRkxeZf7x+cMXuMMdm9GGgFeilDE/4mh5D0=";
    nodejs-slim = pkgs.nodejs_26;
  };
in
{
  packages = with pkgs; [
    go1273
    gopls
    golangci-lint
    nodejs_26
    pnpm12180
    ffmpeg
    shellcheck
    shfmt
    hadolint
  ];
}
