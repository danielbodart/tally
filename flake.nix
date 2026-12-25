{
  description = "tally: a Stream Deck + daemon for Linux, configured from one JSON file";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs =
    { self, nixpkgs }:
    let
      inherit (nixpkgs) lib;
      systems = [
        "x86_64-linux"
        "aarch64-linux"
      ];
      forAllSystems = f: lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});

      # THE PACKAGE IS THE RELEASE BINARY, not a build from source, as in
      # consonos: the binaries are built once, by mise's Bun in CI (./run
      # release), tested and published. A release's tag is a commit of its
      # own, a child of the released trunk commit, that adds
      # nix/release.json: the version, and for each system the asset's URL
      # and hash (scripts/release-json.sh writes it; ci.yml's release job
      # commits and tags it). A flake fetched as
      # github:danielbodart/tally/v<V> cannot see its tag, only its commit,
      # which is why the version is in the file.
      #
      # On trunk there is no such file and no package: pin a release tag.
      releaseFile = ./nix/release.json;
      release = if builtins.pathExists releaseFile then lib.importJSON releaseFile else null;

      # The release's binary is a Bun executable with tally and its native
      # code inside. Two things make it run on NixOS, and neither changes a
      # byte that Bun reads:
      #
      # - Its interpreter is set to the store's dynamic linker. Only the
      #   interpreter: patchelf --set-rpath, or the strip and shrink-rpath
      #   of the usual fixup, break the executable, so there is no fixup.
      # - node-hid's native code, which Bun writes out and loads at run
      #   time, needs libudev, libusb and libstdc++. The wrapper puts them
      #   on LD_LIBRARY_PATH, and names them in TALLY_LIBRARY_PATH too, so
      #   tally takes them out again for the commands it runs.
      mkTally =
        pkgs:
        { version, binary }:
        let
          libs = lib.makeLibraryPath [
            pkgs.udev
            pkgs.libusb1
            pkgs.stdenv.cc.cc.lib
          ];
        in
        pkgs.stdenvNoCC.mkDerivation {
          pname = "tally";
          inherit version;
          src = binary;
          dontUnpack = true;
          dontConfigure = true;
          dontBuild = true;
          nativeBuildInputs = [
            pkgs.patchelf
            pkgs.makeBinaryWrapper
          ];
          installPhase = ''
            runHook preInstall
            install -Dm0755 $src $out/libexec/tally
            patchelf --set-interpreter ${pkgs.stdenv.cc.bintools.dynamicLinker} $out/libexec/tally
            makeBinaryWrapper $out/libexec/tally $out/bin/tally \
              --prefix LD_LIBRARY_PATH : ${libs} \
              --set TALLY_LIBRARY_PATH ${libs}
            runHook postInstall
          '';
          dontFixup = true;
          meta = {
            description = "A Stream Deck + daemon for Linux, configured from one JSON file";
            homepage = "https://github.com/danielbodart/tally";
            license = lib.licenses.mit;
            mainProgram = "tally";
            platforms = if release == null then [ ] else builtins.attrNames release.assets;
            sourceProvenance = [ lib.sourceTypes.binaryNativeCode ];
          };
        };

      releasePackages = lib.mapAttrs (
        system: asset:
        let
          pkgs = nixpkgs.legacyPackages.${system};
        in
        {
          default = mkTally pkgs {
            inherit (release) version;
            binary = pkgs.fetchurl { inherit (asset) url hash; };
          };
        }
      ) release.assets;
    in
    {
      packages = if release == null then { } else releasePackages;

      # services.tally, a user service, with this flake's package unless
      # one is given (so, from a release tag).
      homeModules.default = import ./nix/home.nix self;

      # They test the release package, so they exist where nix/release.json
      # does: on a release tag, and in CI's nix job, which writes one for the
      # binaries its own run built (scripts/nix-local-release.sh).
      checks = forAllSystems (
        pkgs:
        let
          system = pkgs.stdenv.hostPlatform.system;
          package = self.packages.${system}.default;
        in
        lib.optionalAttrs (self.packages ? ${system}) {
          inherit package;
          # The installed binary says the version release.json gives it.
          version = pkgs.runCommand "tally-version" { } ''
            got=$(${lib.getExe package} --version)
            [ "$got" = ${lib.escapeShellArg release.version} ] || { echo "the binary says $got, the release ${release.version}"; exit 1; }
            touch $out
          '';
          # The installed binary draws: resvg and the fonts inside it work.
          render = pkgs.runCommand "tally-render" { } ''
            ${lib.getExe package} check --config ${./examples/dan-desktop.json}
            ${lib.getExe package} render --config ${./examples/dan-desktop.json} --out $out
            [ -s $out/deck.png ] || { echo "no deck.png"; exit 1; }
          '';
          home = import ./nix/home-eval.nix { inherit pkgs lib self; };
        }
      );

      formatter = forAllSystems (pkgs: pkgs.nixfmt);
    };
}
