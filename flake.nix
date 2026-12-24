{
    inputs = {
        nixpkgs.url = "github:NixOS/nixpkgs";
        flake-utils.url = "github:numtide/flake-utils";
    };

    outputs = { self, nixpkgs, flake-utils }: flake-utils.lib.eachDefaultSystem (system:
        let
            pkgs = import nixpkgs { inherit system; };
        in {
            devShells.default = pkgs.mkShell {
                packages = with pkgs; [
                    go_1_26
                    golangci-lint
                    nodejs
                    pnpm
                    ffmpeg
                ];

                shellHook = ''
                    export PNPM_HOME="$(git rev-parse --show-toplevel 2>/dev/null || pwd)/.local_pnpm"
                    mkdir -p "$PNPM_HOME"
                '';
            };
        }
    );
}
