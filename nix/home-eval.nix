# The home-manager module, evaluated against just the options it sets, so the
# check needs no home-manager input: the service runs this flake's binary
# on the settings, checked, with the tools of the commands on PATH; playerctld is
# on unless turned off, tally starts after it, and its D-Bus activation
# starts the unit; a theme block, theme colours, a sleep block and headset objects in the
# settings pass through to the checked config; and nothing is set when it
# is off.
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

  settings = lib.importJSON ../examples/dan-desktop.json;
  on = eval {
    enable = true;
    inherit settings;
  };
  # The free-form settings carry the optional theme object as it is.
  themedSettings = lib.importJSON ../examples/original-theme.json;
  themed = eval {
    enable = true;
    settings = themedSettings;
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
        enabled = true;
        quietMs = 300;
      };
    };
  };
  # The headset objects pass `tally check` and stay: the mic key (with
  # recording and needs) and the mic dial, the headset's setup key (with
  # pauseMedia and autoSwitch), and the mix dial.
  headset = eval {
    enable = true;
    settings = settings // {
      keys = lib.imap0 (
        i: k:
        if i == 0 then
          k
          // {
            headset.role = "mic";
            recording = true;
            needs.vocaster_hostmic = "alsa_input.usb-Focusrite_Vocaster_Two_USB-00.pro-input-0";
          }
        else if i == 2 then
          k
          // {
            headset = {
              role = "output";
              batteryLow = 30;
              pauseMedia = true;
              autoSwitch = {
                on = [ "audio-switch" "Arctis Nova 3X" ];
                off = [ "audio-switch" "Speakers" ];
              };
            };
          }
        else
          k
      ) settings.keys;
      dials = lib.imap0 (
        i: d:
        if i == 0 then
          d // { headset.role = "mic"; }
        else if i == 2 then
          d // { headset.role = "mix"; }
        else
          d
      ) settings.dials;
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
  headsetStart = headset.systemd.user.services.tally.Service.ExecStart;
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
  themedSettings.theme.key.labelSize == 17
) "the example has no theme";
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
  # The checked config of the headset settings still has the headset.
  config=$(grep -o '/nix/store/[^ ]*-tally-config.json' ${headsetStart})
  grep -q '"batteryLow": *30' "$config" || { echo "no headset in $config"; cat "$config"; exit 1; }
  for want in '"recording": *true' '"pauseMedia": *true' '"role": *"mix"' '"vocaster_hostmic": *"alsa_input' '"autoSwitch"'; do
    grep -q "$want" "$config" || { echo "no $want in $config"; cat "$config"; exit 1; }
  done
  touch $out
''
