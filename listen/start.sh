#!/bin/bash
# Starts dictation from the source tree. The settings are in ~/.config/aura/listen.
# In Aura it is enough to turn it on in the settings.
exec "$(dirname "$(readlink -f "$0")")/aura-listen" "$@"
