#!/bin/sh
set -eu
if [ "$1" = configure ]; then
  /usr/lib/skalet-installer/setup configure
fi
