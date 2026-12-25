#!/bin/sh
# Rebuilds rsrc_windows_amd64.syso (icon, manifest, version). Only needed after changing them.
# Debian/Ubuntu: apt install binutils-mingw-w64-x86-64
cd "$(dirname "$0")" && x86_64-w64-mingw32-windres --preprocessor=gcc --preprocessor-arg=-E --preprocessor-arg=-xc --preprocessor-arg=-DRC_INVOKED -O coff -o ../rsrc_windows_amd64.syso epiccarryon.rc
