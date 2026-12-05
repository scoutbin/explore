#!/bin/sh
# The typical explore run that pin.lock describes: mapping, searching and
# outlining this repository, with the cache on. Run it wrapped by pin, after
# scripts/build.sh.
#
#   pin enforce scripts/pin-run.sh
set -eu

bin/explore map --root .
bin/explore find --root . Cache
bin/explore refs --root . Open
bin/explore outline --root . internal/app/app.go
