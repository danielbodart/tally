# The home-manager module, evaluated against just the options it sets, so the
# check needs no home-manager input: the service runs this flake's binary
# on the settings, checked, with the tools of the commands on PATH; playerctld is
# on unless turned off, tally starts after it, and its D-Bus activation
# starts the unit; the headset fields and the audio section of the example, and a
# theme block, theme colours and a sleep block added to it, pass through to the
# checked config; and nothing is set when it is off.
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
      services.playerctld.package = lib.mkOption {
        type = lib.types.package;
        default = pkgs.playerctl;
      };
      xdg.dataFile = lib.mkOption {
        type = lib.types.attrsOf lib.types.anything;
        default = { };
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

  # Dan's desk: it has an audio section with recording and needs for the mic
  # key, a headset output key with pauseMedia and autoSwitch, and the mic and
  # mix dials of the headset.
  settings = lib.importJSON ../examples/desk.json;
  on = eval {
    enable = true;
    inherit settings;
  };
  # The free-form settings carry the optional theme object as it is.
  themed = eval {
    enable = true;
    settings = settings // {
      theme.key.labelSize = 17;
    };
  };
  # The theme's colours pass `tally check` and stay.
  coloured = eval {
    enable = true;
    settings = settings // {
      theme.colors = {
        active = "#14C8B4";
        level = "#22B8E6";
      };
    };
  };
  # The optional sleep object passes `tally check` and stays.
  slept = eval {
    enable = true;
    settings = settings // {
      sleep = {
        source = "display";
        state = "off";
        quietMs = 300;
      };
    };
  };
  noPlayerctld = eval {
    enable = true;
    playerctld = false;
  };
  off = eval { };

  package = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
  unit = on.systemd.user.services.tally;
  start = unit.Service.ExecStart;
  themedStart = themed.systemd.user.services.tally.Service.ExecStart;
  sleptStart = slept.systemd.user.services.tally.Service.ExecStart;
  colouredStart = coloured.systemd.user.services.tally.Service.ExecStart;
in
assert lib.assertMsg (unit.Service.Restart == "always") "not restarted";
assert lib.assertMsg (
  unit.Install.WantedBy == [ "graphical-session.target" ]
) "not started with the session";
assert lib.assertMsg on.services.playerctld.enable "playerctld off";
assert lib.assertMsg (
  lib.elem "playerctld.service" unit.Unit.After && unit.Unit.Wants == [ "playerctld.service" ]
) "not ordered after playerctld";
assert lib.assertMsg (lib.hasInfix "SystemdService=playerctld.service"
  on.xdg.dataFile."dbus-1/services/org.mpris.MediaPlayer2.playerctld.service".text
) "D-Bus activation does not start the unit";
assert lib.assertMsg (
  noPlayerctld.xdg.dataFile == { } && noPlayerctld.systemd.user.services.tally.Unit.Wants == [ ]
) "playerctld wired in when off";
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
  # The checked config of the themed settings still has the theme.
  config=$(grep -o '/nix/store/[^ ]*-tally-config.json' ${themedStart})
  grep -q '"labelSize": *17' "$config" || { echo "no theme in $config"; cat "$config"; exit 1; }
  # The checked config of the coloured settings still has the colours.
  config=$(grep -o '/nix/store/[^ ]*-tally-config.json' ${colouredStart})
  grep -q '"active": *"#14C8B4"' "$config" || { echo "no colours in $config"; cat "$config"; exit 1; }
  # The checked config of the slept settings still has the sleep.
  config=$(grep -o '/nix/store/[^ ]*-tally-config.json' ${sleptStart})
  grep -q '"quietMs": *300' "$config" || { echo "no sleep in $config"; cat "$config"; exit 1; }
  # The checked config of the example still has the headset fields and the audio section.
  config=$(grep -o '/nix/store/[^ ]*-tally-config.json' ${start})
  for want in '"recording": *\[' '"pauseMedia": *true' '"role": *"output"' '"role": *"mix"' '"vocaster_hostmic": *"alsa_input' '"autoSwitch"'; do
    grep -q "$want" "$config" || { echo "no $want in $config"; cat "$config"; exit 1; }
  done
  touch $out
''
