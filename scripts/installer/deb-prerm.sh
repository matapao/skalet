#!/bin/sh
set -eu
if [ "$1" = remove ] || [ "$1" = deconfigure ]; then
  /usr/lib/skalet-installer/setup remove
fi
