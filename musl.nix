# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>
# Native-host tools generate eBPF; the C compiler targets static Linux musl.
{ pkgs ? import <nixpkgs> {} }:

import ./shell.nix {
  inherit pkgs;
  useMusl = true;
}
