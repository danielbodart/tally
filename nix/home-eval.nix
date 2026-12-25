# The home-manager module, evaluated against just the options it sets, so the
# check needs no home-manager input: the service runs this flake's binary
# on the settings, checked, with the triggers' tools on PATH; playerctld is
# on unless turned off; and nothing is set when it is off.
{
  pkgs,
  lib,
  self,
}:

let
  stub = {
    options = {
      home.packages = lib.mkOption {
        type = lib.types.listOf lib.types.package;
        default = [ ];
      };
      systemd.user.services = lib.mkOption {
        type = lib.types.attrsOf lib.types.anything;
        default = { };
      };
      services.playerctld.enable = lib.mkOption {
        type = lib.types.bool;
        default = false;
      };
    };
  };
  eval =
    settings:
    (lib.evalModules {
      modules = [
        stub
        self.homeModules.default
        {
          _module.args.pkgs = pkgs;
          services.tally = settings;
        }
      ];
    }).config;

  settings = lib.importJSON ../examples/dan-desktop.json;
  on = eval {
    enable = true;
    inherit settings;
  };
  noPlayerctld = eval {
    enable = true;
    playerctld = false;
  };
  off = eval { };

  package = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
  unit = on.systemd.user.services.tally;
  start = unit.Service.ExecStart;
in
assert lib.assertMsg (unit.Service.Restart == "always") "not restarted";
assert lib.assertMsg (
  unit.Install.WantedBy == [ "graphical-session.target" ]
) "not started with the session";
assert lib.assertMsg on.services.playerctld.enable "playerctld off";
assert lib.assertMsg (
  !noPlayerctld.services.playerctld.enable
) "playerctld on when asked not to be";
assert lib.assertMsg (on.home.packages == [ package ]) "packages ${toString on.home.packages}";
assert lib.assertMsg (
  off.systemd.user.services == { } && off.home.packages == [ ]
) "disabled but configured";
# The start script, read when the check is built rather than when it is
# evaluated, so other systems' checks still evaluate here.
pkgs.runCommand "tally-home-eval" { } ''
  grep -qF '${package}/bin/tally --config /nix/store/' ${start} || { cat ${start}; exit 1; }
  grep -qF '${pkgs.playerctl}/bin' ${start} || { echo "playerctl not on PATH"; exit 1; }
  touch $out
''
