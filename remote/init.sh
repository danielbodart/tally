#!/bin/sh
# /data/init.sh of a remote with tally (docs/harmony-remote.md). rcS runs "init.sh start" after the drivers and SSH.
[ "$1" = start ] || exit 0
killall watchdog 2>/dev/null
/data/tally/start run
# The starter ended, or is damaged. The remote stays on for SSH, with no light.
echo 0 > /sys/class/backlight/ap3156_backlight/brightness
echo 0 > /sys/class/leds/tps6507x:white/brightness
exec watchdog -T 60 -t 5 /dev/watchdog
