{ self, ... }:
{
  perSystem =
    {
      pkgs,
      lib,
      self',
      ...
    }:
    let
      # The release main.go stamps (bumped at each release), then the commit:
      # 0.19.0-unstable-1a2b3c4 is a build of main after 0.19.0.
      release = lib.pipe ../cmd/tusk-php/main.go [
        builtins.readFile
        (lib.splitString "\n")
        (map (builtins.match "[[:space:]]*version[[:space:]]*=[[:space:]]*\"([^\"]+)\".*"))
        (lib.findFirst (m: m != null) (throw "cmd/tusk-php/main.go declares no version"))
        builtins.head
      ];
      version = "${release}-unstable-${self.shortRev or self.dirtyShortRev or "dirty"}";
    in
    {
      packages = {
        tusk-php = pkgs.buildGoModule {
          pname = "tusk-php";
          inherit version;

          src = lib.fileset.toSource {
            root = ../.;
            fileset = lib.fileset.intersection (lib.fileset.gitTracked ../.) (
              lib.fileset.unions [
                ../go.mod
                ../go.sum
                ../cmd
                ../internal
              ]
            );
          };

          vendorHash = "sha256-2tmC7aPoJIUrN7CNWusSwoLiyfdTp5t+wliS8kPvq2c=";

          subPackages = [ "cmd/tusk-php" ];

          env.CGO_ENABLED = 0;

          ldflags = [
            "-s"
            "-w"
            "-X main.version=${version}"
          ];

          doCheck = false;

          meta = {
            description = "PHP language server with Laravel and Symfony awareness";
            homepage = "https://github.com/Tusk-PHP/lsp";
            license = lib.licenses.mit;
            mainProgram = "tusk-php";
            platforms = lib.platforms.unix;
          };
        };
        default = self'.packages.tusk-php;
      };

      apps = {
        tusk-php = {
          type = "app";
          program = lib.getExe self'.packages.tusk-php;
          meta.description = self'.packages.tusk-php.meta.description;
        };
        default = self'.apps.tusk-php;
      };
    };
}
