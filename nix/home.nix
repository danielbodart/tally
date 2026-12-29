# tally as a home-manager user service.
#
# It belongs to a login session rather than the system: the deck is the
# seat's (uaccess gives it to the user at the seat), and the commands it
# runs talk to that user's sound server and media players.
self:
{
  config,
  lib,
  pkgs,
  ...
}:

let
  cfg = config.services.tally;
  json = pkgs.formats.json { };
  raw = json.generate "tally.json" cfg.settings;

  # The config, checked by the same binary that reads it, so a mistake
  # fails the switch and not the service.
  configFile =
    if cfg.checkConfig then
      pkgs.runCommand "tally-config.json" { } ''
        ${lib.getExe cfg.package} check --config ${raw}
        cp ${raw} $out
      ''
    else
      raw;

  # The service's PATH is the user manager's, which has the user's own
  # commands. This adds the tools of cfg.path in front, for the commands
  # of the config.
  start = pkgs.writeShellScript "tally-start" ''
    export PATH=${lib.makeBinPath cfg.path}''${PATH:+:$PATH}
    exec ${lib.getExe cfg.package} --config ${configFile}
  '';
in
{
  options.services.tally = {
    enable = lib.mkEnableOption "tally, a Stream Deck + daemon";

    package = lib.mkOption {
      type = lib.types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
      defaultText = lib.literalExpression "tally.packages.\${system}.default";
      description = "The tally package to run.";
    };

    settings = lib.mkOption {
      inherit (json) type;
      default = {
        version = 2;
      };
      example = lib.literalExpression ''
        {
          version = 2;
          brightness = 70;
          keys = [
            {
              id = "speakers";
              icon = "speaker";
              label = "Speakers";
              press = [ "audio-switch" "Speakers" ];
              status = [ "audio-switch" "--current" ];
              states.Speakers = { sub = "Active"; tone = "active"; };
              states.default.sub = "Ready";
              refresh = [ "audio" ];
            }
          ];
          # Optional: larger text and icons on every key and panel.
          theme.key = { iconSize = 46; labelSize = 20; };
          theme.panel.bigSize = 34;
          # Optional: other main colours, as #RRGGBB.
          theme.colors.active = "#14C8B4";
        }
      '';
      description = ''
        The layout, as the README describes it. It becomes the JSON file
        that tally reads. It must have `version = 2`.
      '';
    };

    checkConfig = lib.mkOption {
      type = lib.types.bool;
      default = true;
      description = "Check the settings with `tally check` when the configuration is built.";
    };

    path = lib.mkOption {
      type = lib.types.listOf lib.types.package;
      default = [
        pkgs.pulseaudio
        pkgs.playerctl
        pkgs.systemd
        pkgs.pipewire
      ];
      defaultText = lib.literalExpression "[ pkgs.pulseaudio pkgs.playerctl pkgs.systemd pkgs.pipewire ]";
      description = ''
        Packages put on the service's PATH, in front of the user's own,
        for the commands of the config: for example `playerctl` for the
        media keys, and `pactl` for the scripts that set the volume.
        tally reads the sound server, the media players and the deck
        natively. It runs `pw-dump` (pipewire) to see which program uses
        a camera; without it, a camera key sees only the programs that
        open the camera directly.
      '';
    };

    playerctld = lib.mkOption {
      type = lib.types.bool;
      default = true;
      description = ''
        Run playerctld, which follows the most recently active media
        player, so `playerctl --player playerctld` controls the player that
        played last, as GNOME's media keys do.
      '';
    };
  };

  config = lib.mkIf cfg.enable {
    home.packages = [ cfg.package ];

    services.playerctld.enable = lib.mkIf cfg.playerctld true;

    # playerctl's D-Bus file starts playerctld itself, outside systemd, when
    # something calls it first, and tally does at start (the "media" status
    # asks playerctld for the active player). The unit then
    # fails: "playerctld is already running". This file, in the user's own
    # data directory, comes before the package's and gives the same name
    # the unit, so both ways start the one systemd service.
    xdg.dataFile."dbus-1/services/org.mpris.MediaPlayer2.playerctld.service" = lib.mkIf cfg.playerctld {
      text = ''
        [D-BUS Service]
        Name=org.mpris.MediaPlayer2.playerctld
        Exec=${config.services.playerctld.package}/bin/playerctld
        SystemdService=playerctld.service
      '';
    };

    systemd.user.services.tally = {
      Unit = {
        Description = "tally: a Stream Deck + daemon";
        Documentation = "https://github.com/danielbodart/tally";
        After = [
          "graphical-session.target"
          "pipewire-pulse.service"
        ]
        ++ lib.optional cfg.playerctld "playerctld.service";
        Wants = lib.optional cfg.playerctld "playerctld.service";
        PartOf = [ "graphical-session.target" ];
        X-Restart-Triggers = [ "${configFile}" ];
      };

      Service = {
        ExecStart = "${start}";
        # A config error or a lost sound server. A missing deck never ends
        # the process; tally waits for it.
        Restart = "always";
        RestartSec = 5;
      };

      Install.WantedBy = [ "graphical-session.target" ];
    };
  };
}
